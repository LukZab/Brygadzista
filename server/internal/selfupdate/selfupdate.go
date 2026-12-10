// Package selfupdate sprawdza najnowsze wydanie na GitHubie, pobiera paczkę instalacyjną i przekazuje ją
// do wąskiego, należącego do roota skryptu pomocniczego (uruchamianego przez doas), który podmienia program i panel.
package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	AssetName = "brygadzista-bundle.tar.gz"
	maxBundle = 100 << 20
)

// Release — najnowsze wydanie.
type Release struct {
	Tag       string `json:"tag"`
	Notes     string `json:"notes"`
	Published string `json:"published"`
	AssetURL  string `json:"-"`
	SumURL    string `json:"-"`
}

// Client — dostęp do GitHub Releases i instalacja przez skrypt pomocniczy.
type Client struct {
	Repo   string       // np. LukZab/Brygadzista
	API    string       // domyślnie https://api.github.com
	Dir    string       // katalog na pobraną paczkę (zapisywalny dla usługi); skrypt pomocniczy czyta z niego bundle.tar.gz
	Helper string       // ścieżka skryptu pomocniczego (uruchamiany przez doas)
	HTTP   *http.Client // opcjonalnie
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (c *Client) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "brygadzista-updater")
	resp, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub: HTTP %d (%s)", resp.StatusCode, url)
	}
	return resp, nil
}

// Latest zwraca najnowsze wydanie z paczką instalacyjną.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	api := c.API
	if api == "" {
		api = "https://api.github.com"
	}
	resp, err := c.get(ctx, api+"/repos/"+c.Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	var j struct {
		Tag       string `json:"tag_name"`
		Body      string `json:"body"`
		Published string `json:"published_at"`
		Assets    []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&j); err != nil {
		return Release{}, err
	}
	r := Release{Tag: j.Tag, Notes: strings.TrimSpace(j.Body), Published: j.Published}
	for _, a := range j.Assets {
		switch a.Name {
		case AssetName:
			r.AssetURL = a.URL
		case AssetName + ".sha256":
			r.SumURL = a.URL
		}
	}
	if r.Tag == "" || r.AssetURL == "" {
		return r, fmt.Errorf("wydanie %q nie zawiera pliku %s", r.Tag, AssetName)
	}
	return r, nil
}

var verRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)

func parse(v string) ([3]int, bool) {
	m := verRe.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out, true
}

// Newer mówi, czy tag jest nowszy od zainstalowanej wersji. Nierozpoznana wersja lokalna (np. „dev”) traktowana jest jako starsza.
func Newer(current, tag string) bool {
	t, ok := parse(tag)
	if !ok {
		return false
	}
	c, ok := parse(current)
	if !ok {
		return true
	}
	for i := 0; i < 3; i++ {
		if t[i] != c[i] {
			return t[i] > c[i]
		}
	}
	return false
}

// Download pobiera paczkę do Dir/bundle.tar.gz (z weryfikacją sumy SHA-256, jeśli wydanie ją zawiera).
func (c *Client) Download(ctx context.Context, r Release) error {
	if err := os.MkdirAll(c.Dir, 0o750); err != nil {
		return err
	}
	var want string
	if r.SumURL != "" {
		resp, err := c.get(ctx, r.SumURL, "application/octet-stream")
		if err != nil {
			return err
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if f := strings.Fields(string(b)); len(f) > 0 {
			want = strings.ToLower(f[0])
		}
	}
	resp, err := c.get(ctx, r.AssetURL, "application/octet-stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	tmp := filepath.Join(c.Dir, "bundle.tar.gz.tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxBundle+1))
	cerr := f.Close()
	if err == nil {
		err = cerr
	}
	if err == nil && n > maxBundle {
		err = fmt.Errorf("paczka jest zbyt duża")
	}
	if err == nil && want != "" && hex.EncodeToString(h.Sum(nil)) != want {
		err = fmt.Errorf("suma SHA-256 paczki się nie zgadza")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, filepath.Join(c.Dir, "bundle.tar.gz"))
}

// Install uruchamia skrypt pomocniczy przez doas (podmienia program i panel; restart wykonuje wywołujący).
func (c *Client) Install(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "doas", c.Helper).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

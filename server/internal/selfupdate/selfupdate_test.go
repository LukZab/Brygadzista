package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		cur, tag string
		want     bool
	}{
		{"v2.0.0", "v2.0.1", true}, {"v2.0.1", "v2.0.1", false}, {"v2.1.0", "v2.0.9", false},
		{"2.0.0-dev", "v2.0.0", false}, {"dev", "v2.0.0", true}, {"v2.0.0", "junk", false}, {"v1.9.9", "v2.0.0", true},
	}
	for _, c := range cases {
		if got := Newer(c.cur, c.tag); got != c.want {
			t.Errorf("Newer(%q,%q)=%v", c.cur, c.tag, got)
		}
	}
}

func TestLatestAndDownload(t *testing.T) {
	payload := []byte("paczka")
	sum := sha256.Sum256(payload)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.9.9","body":"nowości","published_at":"2026-12-10T10:00:00Z","assets":[{"name":"brygadzista-bundle.tar.gz","browser_download_url":"%s/a"},{"name":"brygadzista-bundle.tar.gz.sha256","browser_download_url":"%s/s"}]}`, srv.URL, srv.URL)
		case "/a":
			w.Write(payload)
		case "/s":
			fmt.Fprintf(w, "%s  brygadzista-bundle.tar.gz\n", hex.EncodeToString(sum[:]))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Repo: "o/r", API: srv.URL, Dir: t.TempDir()}
	r, err := c.Latest(context.Background())
	if err != nil || r.Tag != "v9.9.9" || r.Notes != "nowości" {
		t.Fatalf("latest: %+v %v", r, err)
	}
	if err := c.Download(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(c.Dir, "bundle.tar.gz")); string(b) != "paczka" {
		t.Errorf("zawartość: %q", b)
	}
	r.SumURL = srv.URL + "/zla"
	if err := c.Download(context.Background(), r); err == nil {
		t.Error("brak sumy powinien dać błąd")
	}
}

func TestLatestFallsBackToWebOnRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			w.WriteHeader(403)
		case "/o/r/releases/latest":
			w.Header().Set("Location", "/o/r/releases/tag/v3.1.4")
			w.WriteHeader(302)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Repo: "o/r", API: srv.URL, Web: srv.URL, Dir: t.TempDir()}
	r, err := c.Latest(context.Background())
	if err != nil || r.Tag != "v3.1.4" || !strings.HasSuffix(r.AssetURL, "/o/r/releases/download/v3.1.4/brygadzista-bundle.tar.gz") || r.SumURL == "" {
		t.Fatalf("awaryjnie przez www: %+v %v", r, err)
	}
	c.Web = srv.URL + "/brak"
	if _, err := c.Latest(context.Background()); err == nil || !strings.Contains(err.Error(), "limit zapytań") {
		t.Fatalf("czytelny błąd limitu: %v", err)
	}
}

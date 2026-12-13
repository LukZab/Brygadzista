package core

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// MaxAddrLen — maksymalna długość adresu budowy (znaki).
const MaxAddrLen = 200

var coordRe = regexp.MustCompile(`^\s*(-?\d{1,3}(?:[.,]\d+)?)\s*[,; ]\s*(-?\d{1,3}(?:[.,]\d+)?)\s*$`)

// FormatCoords — współrzędne w postaci „52.23000,21.01000”.
func FormatCoords(lat, lng float64) string {
	return strconv.FormatFloat(lat, 'f', 5, 64) + "," + strconv.FormatFloat(lng, 'f', 5, 64)
}

// ParseAddr normalizuje wpisany adres: zwykły tekst, współrzędne („52.23, 21.01”) albo link Google Maps.
// Zwraca postać do zapisu; błąd (po polsku) przy pustym, zbyt długim lub cudzym linku.
func ParseAddr(raw string) (string, string) {
	s := strings.Join(strings.Fields(raw), " ")
	if s == "" {
		return "", "Podaj adres."
	}
	if m := coordRe.FindStringSubmatch(s); m != nil {
		lat, e1 := strconv.ParseFloat(strings.Replace(m[1], ",", ".", 1), 64)
		lng, e2 := strconv.ParseFloat(strings.Replace(m[2], ",", ".", 1), 64)
		if e1 != nil || e2 != nil || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
			return "", "Niepoprawne współrzędne."
		}
		return FormatCoords(lat, lng), ""
	}
	if strings.HasPrefix(strings.ToLower(s), "http") {
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !isMapsHost(u.Hostname()) {
			return "", "Link musi być z Google Maps."
		}
		if len(s) > 500 {
			return "", "Link jest za długi."
		}
		return s, ""
	}
	if len([]rune(s)) > MaxAddrLen {
		return "", "Adres jest za długi (max " + strconv.Itoa(MaxAddrLen) + " znaków)."
	}
	return s, ""
}

func isMapsHost(h string) bool {
	h = strings.ToLower(h)
	return h == "maps.app.goo.gl" || h == "goo.gl" || h == "maps.google.com" || h == "google.com" || strings.HasSuffix(h, ".google.com") ||
		(strings.HasPrefix(h, "google.") || strings.HasPrefix(h, "www.google.")) || h == "g.co"
}

// IsAddrLink — czy zapisany adres to link (używany wprost).
func IsAddrLink(addr string) bool { return strings.HasPrefix(addr, "http") }

// MapsNavURL — link Google Maps, który od razu rozpoczyna nawigację do adresu; zapisany link jest zwracany bez zmian.
func MapsNavURL(addr string) string {
	if addr == "" {
		return ""
	}
	if IsAddrLink(addr) {
		return addr
	}
	return "https://www.google.com/maps/dir/?api=1&destination=" + url.QueryEscape(addr)
}

// MapsViewURL — link Google Maps pokazujący punkt na mapie.
func MapsViewURL(addr string) string {
	if addr == "" {
		return ""
	}
	if IsAddrLink(addr) {
		return addr
	}
	return "https://www.google.com/maps/search/?api=1&query=" + url.QueryEscape(addr)
}

// AddrLabel — adres do wyświetlenia w tekście: link skracamy do „link do mapy”.
func AddrLabel(addr string) string {
	if IsAddrLink(addr) {
		return "link do mapy"
	}
	return addr
}

// SetAddr ustawia adres budowy; pusty raw czyści. Zwraca komunikat błędu.
func (s *Site) SetAddr(raw string) string {
	if strings.TrimSpace(raw) == "" {
		s.Addr = ""
		return ""
	}
	a, msg := ParseAddr(raw)
	if msg != "" {
		return msg
	}
	s.Addr = a
	return ""
}

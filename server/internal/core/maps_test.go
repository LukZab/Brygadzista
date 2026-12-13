package core

import (
	"strings"
	"testing"
)

func TestParseAddr(t *testing.T) {
	cases := []struct {
		in, want string
		bad      bool
	}{
		{"  ul. Długa  5,  Kraków ", "ul. Długa 5, Kraków", false},
		{"52.23, 21.01", "52.23000,21.01000", false},
		{"52,2297 21,0122", "52.22970,21.01220", false},
		{"https://maps.app.goo.gl/abc", "https://maps.app.goo.gl/abc", false},
		{"https://evil.example/x", "", true},
		{"", "", true},
		{"95.0, 10.0", "", true},
		{strings.Repeat("a", 201), "", true},
	}
	for _, c := range cases {
		got, msg := ParseAddr(c.in)
		if (msg != "") != c.bad || got != c.want {
			t.Errorf("ParseAddr(%q) = %q, %q", c.in, got, msg)
		}
	}
}

func TestMapsURLs(t *testing.T) {
	if got := MapsNavURL("ul. Długa 5, Kraków"); got != "https://www.google.com/maps/dir/?api=1&destination=ul.+D%C5%82uga+5%2C+Krak%C3%B3w" {
		t.Error(got)
	}
	if MapsNavURL("") != "" || MapsViewURL("https://maps.app.goo.gl/abc") != "https://maps.app.goo.gl/abc" {
		t.Error("link / pusty")
	}
}

func TestSearchSitesByAddr(t *testing.T) {
	st := &Instance{U1ID: 1, U2ID: 2}
	s := st.GetOrCreateSite(1, "Hala X")
	if s == nil {
		t.Skip("model budów wymaga rejestru")
	}
	s.SetAddr("ul. Łąkowa 3, Gdańsk")
	if len(st.SearchSitesIn(privateView(1), "lakowa")) != 1 {
		t.Error("szukanie po adresie")
	}
}

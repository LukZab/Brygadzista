package sysupdate

import "testing"

func TestTail(t *testing.T) {
	if got := Tail("  krótki\n", 20); got != "krótki" {
		t.Fatalf("bez skracania: %q", got)
	}
	if got := Tail("pierwsza linia\ndruga\ntrzecia", 10); got != "…\ntrzecia" {
		t.Fatalf("skracanie po granicy linii: %q", got)
	}
}

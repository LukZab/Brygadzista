package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPanelUpToDate pilnuje, by web/index.html był dokładnie tym, co powstaje ze źródeł w web/src
// (po zmianie źródeł: go run ./cmd/buildpanel).
func TestPanelUpToDate(t *testing.T) {
	want, err := Build(filepath.Join("..", "..", "web", "src"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join("..", "..", "web", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatal("web/index.html nie pasuje do web/src — uruchom: go run ./cmd/buildpanel")
	}
}

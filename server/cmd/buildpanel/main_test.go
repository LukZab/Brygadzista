package main

import (
	"os"
	"path/filepath"
	"strings"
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

// TestPanelTexts pilnuje jednolitego nazewnictwa w tekstach panelu (zob. pamięć projektu: nazewnictwo).
func TestPanelTexts(t *testing.T) {
	forbidden := []string{"roboczodn", "dniówk", "osobodn", "instancj", "(group_id)", "backup", "(3 dni robocze przed)", "(1 dzień przed)"}
	for _, name := range []string{"index.html", "app.js"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "web", "src", name))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			low := strings.ToLower(line)
			// adresy API i nazwy funkcji z „backup” są techniczne, nie widać ich w panelu
			low = strings.NewReplacer("/api/backup", "", "backupzip", "", "backupconfig", "", "backupnow", "", "backupstatus", "", "selectedbackup", "", "backup.zip", "").Replace(low)
			for _, w := range forbidden {
				if strings.Contains(low, w) {
					t.Errorf("%s:%d: niedozwolone określenie %q", name, i+1, w)
				}
			}
		}
	}
}

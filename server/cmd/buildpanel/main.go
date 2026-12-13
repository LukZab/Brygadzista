// Command buildpanel składa panel WWW z web/src/{index.html,app.css,app.js} w jeden plik web/index.html.
// Na urządzeniu nadal wdrażany jest pojedynczy index.html (stary skrypt aktualizacji kopiuje tylko ten plik).
// Uruchomienie z katalogu server: go run ./cmd/buildpanel
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Build zwraca złożony panel z katalogu źródeł (np. "web/src").
func Build(srcDir string) (string, error) {
	read := func(name string) (string, error) {
		b, err := os.ReadFile(filepath.Join(srcDir, name))
		return string(b), err
	}
	tmpl, err := read("index.html")
	if err != nil {
		return "", err
	}
	for marker, file := range map[string]string{"    /*@include app.css*/": "app.css", "    //@include app.js": "app.js"} {
		body, err := read(file)
		if err != nil {
			return "", err
		}
		if strings.Count(tmpl, marker) != 1 {
			return "", fmt.Errorf("w index.html brak znacznika %q (lub jest ich więcej)", marker)
		}
		tmpl = strings.Replace(tmpl, marker, strings.TrimRight(body, "\n"), 1)
	}
	return tmpl, nil
}

func main() {
	out, err := Build("web/src")
	if err != nil {
		fmt.Fprintln(os.Stderr, "buildpanel:", err)
		os.Exit(1)
	}
	if err := os.WriteFile("web/index.html", []byte(out), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "buildpanel:", err)
		os.Exit(1)
	}
}

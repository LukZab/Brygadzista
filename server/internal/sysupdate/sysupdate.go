// Package sysupdate wykonuje wąski, z góry ustalony zestaw poleceń apk (Alpine) dla komendy administratora /aktualizuj.
// Uprawnienia: usługa działa jako zwykły użytkownik, a `doas` zezwala wyłącznie na `apk update` i `apk upgrade`.
package sysupdate

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Runner — sprawdzanie i instalacja aktualizacji systemu.
type Runner interface {
	Check(ctx context.Context) (string, error)
	Upgrade(ctx context.Context) (string, error)
}

// Apk uruchamia polecenia apk przez doas.
type Apk struct{}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// Tail zwraca ostatnie n znaków (po granicy linii).
func Tail(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	s = string(r[len(r)-n:])
	if i := strings.Index(s, "\n"); i >= 0 {
		s = s[i+1:]
	}
	return "…\n" + s
}

// Check odświeża indeks pakietów i zwraca listę pakietów do aktualizacji (pusta = system aktualny).
func (Apk) Check(ctx context.Context) (string, error) {
	if out, err := run(ctx, "doas", "apk", "update"); err != nil {
		return Tail(out, 1500), err
	}
	out, err := run(ctx, "apk", "list", "-u")
	return strings.TrimSpace(out), err
}

// Upgrade instaluje dostępne aktualizacje.
func (Apk) Upgrade(ctx context.Context) (string, error) {
	out, err := run(ctx, "doas", "apk", "upgrade", "--no-progress")
	return Tail(out, 2500), err
}

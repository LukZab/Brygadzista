package main

import "testing"

func TestEnv(t *testing.T) {
	t.Setenv("BRYGADZISTA_TEST_VAR", "")
	if got := env("BRYGADZISTA_TEST_VAR", "domyślna"); got != "domyślna" {
		t.Fatalf("pusta zmienna: %q", got)
	}
	t.Setenv("BRYGADZISTA_TEST_VAR", "x")
	if got := env("BRYGADZISTA_TEST_VAR", "domyślna"); got != "x" {
		t.Fatalf("ustawiona zmienna: %q", got)
	}
}

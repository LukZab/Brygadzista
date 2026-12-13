package bot

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"brygadzista/internal/core"
	"brygadzista/internal/store"
)

func bigInstance(n int) *core.Instance {
	st := core.NewInstance(-1)
	st.U1ID, st.U2ID = 10, 20
	for i := 0; i < n; i++ {
		st.Entries = append(st.Entries, core.Entry{ID: fmt.Sprint(i), Date: "2026-12-01", Time: "17:00", Type: core.TypeSolo,
			ActorID: 10, Note: "Dom Kowalskich", SiteID: 1, Status: core.StatusActive})
	}
	return st
}

// Koszt, który rośnie z liczbą wpisów: serializacja dla panelu i zapis całej instancji (punkt 11 planu).
func BenchmarkStateAndSave(b *testing.B) {
	s, err := store.Open(filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	for _, n := range []int{500, 5000} {
		st := bigInstance(n)
		b.Run(fmt.Sprintf("panel/%d", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if _, err := json.Marshal(instanceView(st)); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("zapis/%d", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				if err := s.SaveInstance(st); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

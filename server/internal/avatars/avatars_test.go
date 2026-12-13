package avatars

import "testing"

type photos struct{ person, group string }

func (p photos) UserPhotoFileID(int64) (string, error) { return p.person, nil }
func (p photos) ChatPhotoFileID(int64) (string, error) { return p.group, nil }
func (p photos) Download(id string) ([]byte, error)    { return []byte("img:" + id), nil }

func TestFetchAndRead(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	p := photos{person: "os", group: "gr"}
	for id, want := range map[int64]string{5: "img:os", -100500: "img:gr"} {
		if err := s.Fetch(p, id); err != nil {
			t.Fatal(err)
		}
		if got, ok := s.Read(id); !ok || string(got) != want {
			t.Fatalf("%d: %q %v", id, got, ok)
		}
	}
	if err := s.Fetch(photos{}, 9); err != nil {
		t.Fatalf("brak zdjęcia to nie błąd: %v", err)
	}
	for _, id := range []int64{9, 0} {
		if _, ok := s.Read(id); ok {
			t.Fatalf("%d: nie powinno być zdjęcia", id)
		}
	}
}

// Package avatars przechowuje zdjęcia profilowe (osoby, bot, grupy) pobrane z Telegrama.
package avatars

import (
	"fmt"
	"os"
	"path/filepath"

	"brygadzista/internal/tg"
)

// Store — katalog ze zdjęciami: u_<id>.jpg (id>0: osoby i bot), g_<|id|>.jpg (grupy).
type Store struct{ Dir string }

func (s Store) file(id int64) string {
	if id < 0 {
		return filepath.Join(s.Dir, fmt.Sprintf("g_%d.jpg", -id))
	}
	return filepath.Join(s.Dir, fmt.Sprintf("u_%d.jpg", id))
}

// Read zwraca zdjęcie (ok=false gdy brak).
func (s Store) Read(id int64) ([]byte, bool) {
	if id == 0 {
		return nil, false
	}
	b, err := os.ReadFile(s.file(id))
	return b, err == nil
}

// Fetch pobiera i zapisuje zdjęcie dla id (osoba/bot: id>0, grupa: id<0). Brak zdjęcia nie jest błędem.
func (s Store) Fetch(p tg.Photos, id int64) error {
	var fid string
	var err error
	if id < 0 {
		fid, err = p.ChatPhotoFileID(id)
	} else {
		fid, err = p.UserPhotoFileID(id)
	}
	if err != nil || fid == "" {
		return err
	}
	data, err := p.Download(fid)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	tmp := s.file(id) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.file(id))
}

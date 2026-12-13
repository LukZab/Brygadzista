// Package store zapisuje konfigurację i instancje w SQLite (jeden plik, tryb WAL, transakcje).
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"brygadzista/internal/core"

	_ "modernc.org/sqlite"
)

// Store — baza SQLite.
type Store struct {
	db  *sql.DB
	reg *core.Registry
}

const registryKey = "registry"

// Open otwiera (i w razie potrzeby tworzy) bazę.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(db, path); err != nil {
		db.Close()
		return nil, err
	}
	st := &Store{db: db, reg: &core.Registry{}}
	if _, err := st.GetJSON(registryKey, st.reg); err != nil {
		db.Close()
		return nil, fmt.Errorf("rejestr budów: %w", err)
	}
	return st, nil
}

// Registry — budowy i notatki wspólne dla wszystkich grup (jeden obiekt w pamięci, zapisywany razem z instancją).
func (s *Store) Registry() *core.Registry { return s.reg }

// SetRegistry podmienia zawartość rejestru (przywracanie z kopii) i zapisuje ją.
func (s *Store) SetRegistry(r core.Registry) error {
	*s.reg = r
	return s.SetJSON(registryKey, s.reg)
}

// migrations — kolejne wersje schematu (PRAGMA user_version = liczba zastosowanych). Zmiany schematu tylko przez DOPISANIE
// nowej pozycji na końcu; istniejących nie wolno zmieniać. Wersja 1 odpowiada bazie z wydań 2.0.x (CREATE IF NOT EXISTS,
// więc stara baza bez user_version po prostu dostaje numer 1).
var migrations = []string{
	`CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value TEXT NOT NULL);
	 CREATE TABLE IF NOT EXISTS instances (group_id INTEGER PRIMARY KEY, data TEXT NOT NULL);`,
	`CREATE TABLE IF NOT EXISTS audit (id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, source TEXT NOT NULL, actor TEXT NOT NULL DEFAULT '', group_id INTEGER NOT NULL DEFAULT 0, action TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '');
	 CREATE INDEX IF NOT EXISTS audit_group ON audit (group_id, id);`,
	`SELECT 1;`, // v3: dziennik zmian — przekształcenie starych wpisów „ustawienia” (goMigrations)
	`SELECT 1;`, // v4: budowy i notatki przy osobach i parach, nie przy grupach (goMigrations)
}

// goMigrations — dodatkowe kroki w Go wykonywane w tej samej transakcji co SQL migracji o danym indeksie.
var goMigrations = map[int]func(tx *sql.Tx) error{
	2: convertLegacyAudit,  // v3: wpisy „ustawienia” z dziennika w czytelnej postaci (tylko różnice)
	3: moveSitesToRegistry, // v4: budowy i notatki z grup do wspólnego rejestru
}

// moveSitesToRegistry przenosi budowy i notatki zapisane w grupach do rejestru (klucz „registry”): prywatne budowy osoby
// o tej samej nazwie z różnych grup scala w jedną, wspólne — w obrębie pary.
func moveSitesToRegistry(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT group_id, data FROM instances ORDER BY group_id`)
	if err != nil {
		return err
	}
	var insts []*core.Instance
	for rows.Next() {
		var raw string
		var gid int64
		if err := rows.Scan(&gid, &raw); err != nil {
			rows.Close()
			return err
		}
		in := core.NewInstance(gid)
		if err := json.Unmarshal([]byte(raw), in); err != nil {
			rows.Close()
			return err
		}
		insts = append(insts, in)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	reg := &core.Registry{}
	var raw string
	if tx.QueryRow(`SELECT value FROM kv WHERE key = ?`, registryKey).Scan(&raw) == nil {
		_ = json.Unmarshal([]byte(raw), reg)
	}
	if reg.MigrateLegacy(insts) == 0 {
		return nil
	}
	for _, in := range insts {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE instances SET data = ? WHERE group_id = ?`, string(b), in.GroupID); err != nil {
			return err
		}
	}
	b, err := json.Marshal(reg)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, registryKey, string(b))
	return err
}

// convertLegacyAudit zamienia stare wpisy „było: … → jest: …” na listę zmian; nierozpoznanych nie rusza.
func convertLegacyAudit(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id, detail FROM audit WHERE action = 'ustawienia' AND detail LIKE 'było: %'`)
	if err != nil {
		return err
	}
	type upd struct {
		id     int64
		detail string
	}
	var ups []upd
	for rows.Next() {
		var id int64
		var d string
		if err := rows.Scan(&id, &d); err != nil {
			rows.Close()
			return err
		}
		if nd, ok := core.ConvertLegacySettingsDetail(d); ok {
			ups = append(ups, upd{id, nd})
		}
	}
	rows.Close()
	for _, u := range ups {
		if _, err := tx.Exec(`UPDATE audit SET detail = ? WHERE id = ?`, u.detail, u.id); err != nil {
			return err
		}
	}
	return rows.Err()
}

func migrate(db *sql.DB, path string) error {
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("baza ma nowszy schemat (%d) niż ten program (%d) — zaktualizuj program", v, len(migrations))
	}
	if v == 2 { // przed zmianą danych dziennika: kopia pliku bazy obok (VACUUM INTO)
		var n int
		if db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action = 'ustawienia' AND detail LIKE 'było: %'`).Scan(&n) == nil && n > 0 {
			if _, err := db.Exec(`VACUUM INTO ?`, path+".przed-v3"); err != nil {
				if _, statErr := os.Stat(path + ".przed-v3"); statErr != nil { // brak kopii (a nie „już istnieje”) — nie ruszamy danych
					return fmt.Errorf("kopia bazy przed migracją 3: %w", err)
				}
			}
		}
	}
	if v <= 3 { // przed przeniesieniem budów i notatek do rejestru: kopia pliku bazy obok
		var n int
		if db.QueryRow(`SELECT COUNT(*) FROM instances`).Scan(&n) == nil && n > 0 {
			if _, err := db.Exec(`VACUUM INTO ?`, path+".przed-v4"); err != nil {
				if _, statErr := os.Stat(path + ".przed-v4"); statErr != nil {
					return fmt.Errorf("kopia bazy przed migracją 4: %w", err)
				}
			}
		}
	}
	for i := v; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migracja %d: %w", i+1, err)
		}
		if fn := goMigrations[i]; fn != nil {
			if err := fn(tx); err != nil {
				tx.Rollback()
				return fmt.Errorf("migracja %d: %w", i+1, err)
			}
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SchemaVersion zwraca numer schematu bazy.
func (s *Store) SchemaVersion() int {
	var v int
	_ = s.db.QueryRow(`PRAGMA user_version`).Scan(&v)
	return v
}

// Close zamyka bazę.
func (s *Store) Close() error { return s.db.Close() }

// GetKV czyta wartość klucza.
func (s *Store) GetKV(key string) (string, bool) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM kv WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return "", false
	}
	return v, true
}

// SetKV zapisuje wartość klucza.
func (s *Store) SetKV(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// GetJSON / SetJSON — wygodne opakowania na struktury.
func (s *Store) GetJSON(key string, v any) (bool, error) {
	raw, ok := s.GetKV(key)
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal([]byte(raw), v)
}

func (s *Store) SetJSON(key string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.SetKV(key, string(b))
}

// SaveInstance zapisuje instancję (całość jako JSON w jednej transakcji).
func (s *Store) SaveInstance(in *core.Instance) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	rb, err := json.Marshal(s.reg)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO instances(group_id, data) VALUES(?, ?) ON CONFLICT(group_id) DO UPDATE SET data = excluded.data`, in.GroupID, string(b)); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(`INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, registryKey, string(rb)); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// DeleteInstance usuwa instancję.
func (s *Store) DeleteInstance(groupID int64) error {
	_, err := s.db.Exec(`DELETE FROM instances WHERE group_id = ?`, groupID)
	return err
}

// LoadInstances wczytuje wszystkie instancje.
func (s *Store) LoadInstances() ([]*core.Instance, error) {
	rows, err := s.db.Query(`SELECT data FROM instances ORDER BY group_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*core.Instance
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		in := core.NewInstance(0)
		if err := json.Unmarshal([]byte(raw), in); err != nil {
			return nil, err
		}
		in.Reg = s.reg
		in.MigrateStatuses()
		out = append(out, in)
	}
	return out, rows.Err()
}

const auditKeep = 5000

// AddAudit dopisuje wpis dziennika zmian i przycina go do ostatnich auditKeep pozycji.
func (s *Store) AddAudit(r core.AuditRow) error {
	res, err := s.db.Exec(`INSERT INTO audit (ts, source, actor, group_id, action, detail) VALUES (?,?,?,?,?,?)`,
		r.TS, r.Source, r.Actor, r.GroupID, r.Action, r.Detail)
	if err != nil {
		return err
	}
	if id, e := res.LastInsertId(); e == nil && id%100 == 0 {
		_, _ = s.db.Exec(`DELETE FROM audit WHERE id <= ?`, id-auditKeep)
	}
	return nil
}

// ListAudit zwraca najnowsze wpisy (groupID 0 = wszystkie grupy), od najnowszego.
func (s *Store) ListAudit(groupID int64, limit int) ([]core.AuditRow, error) {
	q := `SELECT id, ts, source, actor, group_id, action, detail FROM audit`
	var args []any
	if groupID != 0 {
		q += ` WHERE group_id = ?`
		args = append(args, groupID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.AuditRow
	for rows.Next() {
		var r core.AuditRow
		if err := rows.Scan(&r.ID, &r.TS, &r.Source, &r.Actor, &r.GroupID, &r.Action, &r.Detail); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

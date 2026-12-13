// Brygadzista — bot Telegrama do rozliczania dniówek (wersja serwerowa).
package main

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
	_ "time/tzdata" // strefy czasowe wbudowane (Alpine bez pakietu tzdata)

	"brygadzista/internal/avatars"
	"brygadzista/internal/bot"
	"brygadzista/internal/core"
	"brygadzista/internal/selfupdate"
	"brygadzista/internal/store"
	"brygadzista/internal/sysupdate"
	"brygadzista/internal/tg"
)

type db struct{ *store.Store }

func (d db) SaveConfig(c *bot.Config) error { return d.SetJSON("config", c) }

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

var version = "2.0.0-dev" // nadpisywane w make-bundle.sh (-ldflags -X main.version=…)

func main() {
	dbPath := env("BRYGADZISTA_DB", "brygadzista.db")
	s, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("baza %s: %v", dbPath, err)
	}
	defer s.Close()
	d := db{s}

	cfg := &bot.Config{}
	if _, err := s.GetJSON("config", cfg); err != nil {
		log.Fatalf("konfiguracja: %v", err)
	}
	if t := os.Getenv("BRYGADZISTA_TOKEN"); t != "" && cfg.TgToken == "" { // env tylko jako wartość początkowa; późniejsze zmiany z panelu zapisuje baza
		cfg.TgToken = t
		_ = d.SaveConfig(cfg)
	}
	if cfg.TgToken == "" {
		log.Fatal("brak tokenu bota: ustaw BRYGADZISTA_TOKEN (token z @BotFather)")
	}
	instances, err := s.LoadInstances()
	if err != nil {
		log.Fatalf("instancje: %v", err)
	}

	loc, err := time.LoadLocation(env("BRYGADZISTA_TZ", "Europe/Warsaw"))
	if err != nil {
		log.Fatalf("strefa czasowa: %v", err)
	}

	client := tg.NewClient(cfg.TgToken)
	b := bot.New(client, d, cfg, instances)
	b.Now = func() time.Time { return time.Now().In(loc) }
	b.PanelURL = env("BRYGADZISTA_PANEL_URL", "http://brygadzista.local")
	b.Updater = sysupdate.Apk{}
	b.AppUpdater = &selfupdate.Client{
		Repo:   env("BRYGADZISTA_REPO", "LukZab/Brygadzista"),
		Dir:    env("BRYGADZISTA_UPDATE_DIR", filepath.Join(filepath.Dir(dbPath), "update")),
		Helper: env("BRYGADZISTA_UPDATE_HELPER", "/usr/local/sbin/brygadzista-update"),
	}
	b.BackupDir = env("BRYGADZISTA_BACKUPS", filepath.Join(filepath.Dir(dbPath), "backups"))
	b.DBPath = dbPath
	b.LogPath = env("BRYGADZISTA_LOG", "/var/log/brygadzista.log")
	b.SchemaVersion = s.SchemaVersion
	b.Photos = client
	b.Avatars = &avatars.Store{Dir: env("BRYGADZISTA_AVATARS", filepath.Join(filepath.Dir(dbPath), "avatars"))}
	b.WebIndex = env("BRYGADZISTA_WEB", "/usr/share/brygadzista/index.html")
	b.Version = version
	b.OnTokenChange = func(t string) {
		cfg.TgToken = t
		_ = d.SaveConfig(cfg)
		go func() { time.Sleep(700 * time.Millisecond); os.Exit(0) }()
	}
	b.Restart = func() { time.Sleep(500 * time.Millisecond); os.Exit(0) } // OpenRC (supervise-daemon) uruchomi usługę ponownie

	me, err := client.GetMe()
	if err != nil {
		log.Fatalf("getMe (sprawdź token i dostęp do internetu): %v", err)
	}
	b.SetBotInfo(me.Username, me.ID, me.CanReadAllGroupMessages)
	b.SyncCommands()     // menu „/”: zwykłe komendy w grupach, komplet dla administratora
	b.RefreshKeyboards() // klawiatury grup po aktualizacji bota: tylko tam, gdzie układ się zmienił
	if cfg.AdminID == 0 {
		code := fmt.Sprintf("%06d", rand.Intn(1000000))
		b.SetPairCode(code)
		log.Printf("Brak administratora. Napisz do @%s prywatnie: /start %s", me.Username, code)
	}
	log.Printf("Brygadzista @%s działa (instancje: %d, baza: %s)", me.Username, len(instances), dbPath)
	_ = core.MaxCrew

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: env("BRYGADZISTA_ADDR", ":8080"), Handler: b.Handler()}
	go func() {
		log.Printf("panel WWW: %s", srv.Addr)
		// Port może być jeszcze zajęty przez poprzedni proces (restart/aktualizacja) — ponawiamy, zamiast zostawać bez panelu.
		for try := 0; ; try++ {
			err := srv.ListenAndServe()
			if err == nil || err == http.ErrServerClosed || ctx.Err() != nil {
				return
			}
			log.Printf("serwer HTTP: %v (próba %d, ponawiam za 2 s)", err, try+1)
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
		}
	}()
	b.Run(ctx)
	shCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(shCtx)
	log.Println("zatrzymano")
}

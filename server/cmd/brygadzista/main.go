// Brygadzista — bot Telegrama do rozliczania dniówek (wersja serwerowa).
package main

import (
	"context"
	"fmt"
	"log"
	"math/rand"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // strefy czasowe wbudowane (Alpine bez pakietu tzdata)

	"brygadzista/internal/bot"
	"brygadzista/internal/core"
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
	if t := os.Getenv("BRYGADZISTA_TOKEN"); t != "" && cfg.TgToken != t {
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
	b.Restart = func() { time.Sleep(500 * time.Millisecond); os.Exit(0) } // OpenRC (supervise-daemon) uruchomi usługę ponownie

	me, err := client.GetMe()
	if err != nil {
		log.Fatalf("getMe (sprawdź token i dostęp do internetu): %v", err)
	}
	b.SetBotInfo(me.Username, me.CanReadAllGroupMessages)
	if err := client.SetMyCommands(bot.BotCommands()); err != nil {
		log.Println("setMyCommands:", err)
	}
	if cfg.AdminID == 0 {
		code := fmt.Sprintf("%06d", rand.Intn(1000000))
		b.SetPairCode(code)
		log.Printf("Brak administratora. Napisz do @%s prywatnie: /start %s", me.Username, code)
	}
	log.Printf("Brygadzista @%s działa (instancje: %d, baza: %s)", me.Username, len(instances), dbPath)
	_ = core.MaxCrew

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	b.Run(ctx)
	log.Println("zatrzymano")
}

package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

type config struct {
	addr         string
	databasePath string
	appURL       string // public origin, no trailing slash
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func main() {
	cfg := config{
		addr:         env("ADDR", ":8080"),
		databasePath: env("DATABASE_PATH", "data/app.db"),
		appURL:       strings.TrimRight(env("APP_URL", "http://localhost:8080"), "/"),
	}
	billing, err := stripeFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	if billing == nil {
		log.Println("Stripe is not configured: upgrades are disabled")
	}
	db, err := openStore(cfg.databasePath)
	if err != nil {
		log.Fatal(err)
	}
	handler, err := newApp(cfg, db, billing)
	if err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              cfg.addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("Taskboard is running at %s", cfg.appURL)
	log.Fatal(server.ListenAndServe())
}

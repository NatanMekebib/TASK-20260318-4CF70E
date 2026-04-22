package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pharmaops/backend/internal/api"
	"github.com/pharmaops/backend/internal/auth"
	"github.com/pharmaops/backend/internal/config"
	"github.com/pharmaops/backend/internal/crypto"
	"github.com/pharmaops/backend/internal/database"
	"github.com/pharmaops/backend/internal/scheduler"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to configuration file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	db, err := database.Open(cfg.Database)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer db.Close()

	keystore, err := crypto.LoadOrCreate(cfg.Crypto.DataKeyFile)
	if err != nil {
		log.Fatalf("crypto: %v", err)
	}

	jwtSecret, err := auth.LoadOrCreateSecret(cfg.Auth.JWTSecretFile)
	if err != nil {
		log.Fatalf("jwt secret: %v", err)
	}

	deps := &api.Dependencies{
		Config:    cfg,
		DB:        db,
		Keystore:  keystore,
		JWTSecret: jwtSecret,
	}

	router := api.NewRouter(deps)

	sched := scheduler.New(cfg, db, keystore)
	schedCtx, schedCancel := context.WithCancel(context.Background())
	go sched.Run(schedCtx)

	srv := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("pharmaops: listening on %s", cfg.Server.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Printf("pharmaops: shutdown signal received")

	schedCancel()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

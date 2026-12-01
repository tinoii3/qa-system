package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/connected-tech/qa-test-runs/internal/api"
	"github.com/connected-tech/qa-test-runs/internal/config"
	"github.com/connected-tech/qa-test-runs/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, config.DatabaseURL())
	if err != nil {
		log.Fatalf("database: %v\n(start it with: docker compose up -d db)", err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	webDir := config.Env("WEB_DIR", "../web/dist")
	if _, err := os.Stat(webDir); err != nil {
		log.Printf("frontend not found at %s (build it with: cd web && npm run build). API still runs.", webDir)
		webDir = ""
	}
	srv := &api.Server{Store: st, ClipsDir: config.Env("CLIPS_DIR", "../fixtures/clips"), WebDir: webDir}

	addr := config.Env("ADDR", ":8080")
	httpSrv := &http.Server{Addr: addr, Handler: srv.Routes(), ReadHeaderTimeout: 10 * time.Second}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	log.Printf("QA page: http://localhost%s   API: http://localhost%s/api", addr, addr)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

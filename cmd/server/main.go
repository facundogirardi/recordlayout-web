// Command server levanta recordlayout-web: API + frontend embebido.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/facundogirardi/recordlayout-web/internal/server"
	"github.com/facundogirardi/recordlayout-web/internal/web"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	port := os.Getenv("PORT") // Cloud Run lo define
	if port == "" {
		port = "8080"
	}
	static := web.Dist()
	if static == nil {
		log.Warn("frontend no compilado: solo se sirve la API (ejecutá npm run build en web/)")
	}

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           server.New(static, log),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Info("escuchando", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("servidor", "err", err)
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil {
		log.Error("apagado", "err", err)
	}
}

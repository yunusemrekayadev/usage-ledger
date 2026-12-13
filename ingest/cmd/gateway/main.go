package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/yunusemrekayadev/usage-ledger/ingest"
)

func run(ctx context.Context) error {
	target, err := url.Parse(os.Getenv("DASHBOARD_URL"))
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return errors.New("DASHBOARD_URL must be an HTTP origin")
	}
	config, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		return errors.New("invalid PostgreSQL configuration")
	}
	config.MaxConns = 12
	config.ConnConfig.RuntimeParams["statement_timeout"] = "4500"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return err
	}
	defer pool.Close()

	proxy := &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(target)
		},
	}
	server := &http.Server{
		Addr:              ":8080",
		Handler:           (ingest.Store{DB: pool}).Handler(proxy),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      12 * time.Second,
		IdleTimeout:       45 * time.Second,
		BaseContext:       func(_ net.Listener) context.Context { return ctx },
	}
	result := make(chan error, 1)
	go func() { result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return server.Shutdown(stop)
	}
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx); err != nil {
		slog.Error("Usage Ledger gateway stopped", "error", err)
		os.Exit(1)
	}
}

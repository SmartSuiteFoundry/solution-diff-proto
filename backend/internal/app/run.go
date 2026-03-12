package app

import (
    "context"
    "fmt"
    "log"
    "net/http"
    "time"

    "smartman/backend/internal/config"
    "smartman/backend/internal/db"
    "smartman/backend/internal/httpapi"
)

func Run(ctx context.Context) error {
    cfg, err := config.Load()
    if err != nil {
        return fmt.Errorf("load config: %w", err)
    }

    conn, err := db.Open(ctx, cfg.DatabaseURL)
    if err != nil {
        return fmt.Errorf("connect db: %w", err)
    }
    defer conn.Close()

    if err = db.EnsureSchema(ctx, conn); err != nil {
        return fmt.Errorf("ensure schema: %w", err)
    }

    server := &http.Server{
        Addr:              cfg.ListenAddr,
        Handler:           httpapi.NewRouter(conn),
        ReadHeaderTimeout: 5 * time.Second,
    }

    errCh := make(chan error, 1)
    go func() {
        log.Printf("smartman api listening on %s", cfg.ListenAddr)
        if serveErr := server.ListenAndServe(); serveErr != nil && serveErr != http.ErrServerClosed {
            errCh <- serveErr
        }
    }()

    select {
    case <-ctx.Done():
        shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
        defer cancel()
        return server.Shutdown(shutdownCtx)
    case serveErr := <-errCh:
        return serveErr
    }
}

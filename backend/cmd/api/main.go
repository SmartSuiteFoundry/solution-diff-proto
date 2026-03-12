package main

import (
    "context"
    "log"
    "os/signal"
    "syscall"

    "smartman/backend/internal/app"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    if err := app.Run(ctx); err != nil {
        log.Fatalf("api exited with error: %v", err)
    }
}

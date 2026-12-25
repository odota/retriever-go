package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/odota/retriever-go/internal/config"
	"github.com/odota/retriever-go/internal/server"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	retriever, err := server.New(cfg)
	if err != nil {
		log.Fatalf("init error: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		retriever.SelfDestruct()
	}()

	if err := retriever.Start(ctx); err != nil {
		log.Fatalf("server error: %v", err)
	}
	os.Exit(0)
}

package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"goecs-web/internal/server"
)

func main() {
	syscall.Umask(0077)
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if err := server.Serve(ctx); err != nil {
		log.Fatal(err)
	}
}

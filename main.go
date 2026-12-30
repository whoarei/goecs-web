package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"goecs-web/internal/password"
	"goecs-web/internal/server"
)

func main() {
	syscall.Umask(0077)
	if len(os.Args) > 1 {
		if err := password.Command(os.Args[1:]); err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	if err := server.Serve(ctx); err != nil {
		log.Fatal(err)
	}
}

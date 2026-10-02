package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/chi-net/yapfa/internal/handler"
	"github.com/chi-net/yapfa/internal/service"
)

// Pod file agent is used for get file info, list, upload or download files.
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	h, err := handler.New("/data")
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, h.Close())
	}()
	client := service.NewClient(h.Instance())
	return client.Start(ctx)
}

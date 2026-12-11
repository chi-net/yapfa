package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/chi-net/yapfa/internal/handler"
	"github.com/chi-net/yapfa/internal/service"
)

const defaultSocketPath = "/tmp/yapfa.sock"

// Pod file agent is used for get file info, list, upload or download files.
func main() {
	log.SetOutput(os.Stderr)
	if err := run(os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(args []string) (err error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(args) > 0 && args[0] == "dial" {
		socketPath := resolveSocketPath(args[1:])
		return dialUnix(ctx, socketPath, os.Stdin, os.Stdout)
	}

	fs := flag.NewFlagSet("yapfa", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	listen := fs.String("listen", envOrDefault("YAPFA_LISTEN", service.DefaultListenAddr), "listen address (e.g. :8080 or unix:///tmp/yapfa.sock)")
	root := fs.String("root", envOrDefault("YAPFA_ROOT", "/data"), "data root directory")
	if err := fs.Parse(args); err != nil {
		return err
	}

	h, err := handler.New(*root)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, h.Close())
	}()
	client := service.NewClient(h.Instance())
	return client.StartOn(ctx, *listen)
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func resolveSocketPath(args []string) string {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return strings.TrimSpace(args[0])
	}
	return envOrDefault("YAPFA_SOCKET", defaultSocketPath)
}

// dialUnix bridges stdin/stdout to a local Unix Domain Socket without writing
// any diagnostic output to stdout.
func dialUnix(ctx context.Context, socketPath string, stdin io.Reader, stdout io.Writer) error {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", socketPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		_ = conn.Close()
	}()

	stdinDone := make(chan error, 1)
	go func() {
		_, copyErr := io.Copy(conn, stdin)
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
		stdinDone <- copyErr
	}()

	_, readErr := io.Copy(stdout, conn)
	// Return once the server closes its write side (response complete);
	// do not hang waiting for a blocked stdin pipe.
	_ = conn.Close()
	if readErr != nil && ctx.Err() == nil {
		return readErr
	}
	select {
	case writeErr := <-stdinDone:
		if writeErr != nil && !errors.Is(writeErr, net.ErrClosed) && ctx.Err() == nil {
			return writeErr
		}
	default:
	}
	return nil
}

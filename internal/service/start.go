package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chi-net/yapfa/gen/yapfa/v1/yapfa_v1connect"
)

const DefaultListenAddr = ":8080"

func parseListenAddr(raw string) (network, address string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "tcp", DefaultListenAddr, nil
	}
	if strings.HasPrefix(trimmed, "unix://") {
		path := strings.TrimPrefix(trimmed, "unix://")
		if path == "" {
			return "", "", errors.New("unix listen path is empty")
		}
		return "unix", path, nil
	}
	if strings.HasPrefix(trimmed, "unix:") {
		path := strings.TrimPrefix(trimmed, "unix:")
		if path == "" {
			return "", "", errors.New("unix listen path is empty")
		}
		return "unix", path, nil
	}
	if strings.HasPrefix(trimmed, "tcp://") {
		addr := strings.TrimPrefix(trimmed, "tcp://")
		if addr == "" {
			return "", "", errors.New("tcp listen address is empty")
		}
		return "tcp", addr, nil
	}
	if strings.Contains(trimmed, "://") {
		return "", "", fmt.Errorf("unsupported listen address scheme: %q", trimmed)
	}
	return "tcp", trimmed, nil
}

func (c *Client) Start(ctx context.Context) error {
	return c.StartOn(ctx, DefaultListenAddr)
}

func (c *Client) StartOn(ctx context.Context, listen string) error {
	network, address, err := parseListenAddr(listen)
	if err != nil {
		return err
	}

	if network == "unix" {
		if err := os.Remove(address); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	ln, err := net.Listen(network, address)
	if err != nil {
		return err
	}
	if network == "unix" {
		if err := os.Chmod(address, 0o600); err != nil {
			_ = ln.Close()
			_ = os.Remove(address)
			return err
		}
		defer func() {
			_ = os.Remove(address)
		}()
	}

	mux := http.NewServeMux()
	path, handler := yapfa_v1connect.NewYAPFAHandler(c.handler)
	mux.Handle(path, handler)
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)

	s := &http.Server{
		Handler:   mux,
		Protocols: p,
	}
	done := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := s.Shutdown(shutdownCtx); err != nil {
				_ = s.Close()
			}
		case <-done:
		}
	}()

	err = s.Serve(ln)
	close(done)
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return err
}

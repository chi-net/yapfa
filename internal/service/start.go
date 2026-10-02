package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/chi-net/yapfa/gen/yapfa/v1/yapfa_v1connect"
)

func (c *Client) Start(ctx context.Context) error {
	mux := http.NewServeMux()
	path, handler := yapfa_v1connect.NewYAPFAHandler(c.handler)
	mux.Handle(path, handler)
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)

	s := &http.Server{
		Addr:      ":8080",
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

	err := s.ListenAndServe()
	close(done)
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) && ctx.Err() != nil {
		return nil
	}
	return err
}

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chi-net/yapfa/internal/handler"
	"github.com/chi-net/yapfa/internal/service"
	"github.com/chi-net/yapfa/pkg"
)

type pipeConn struct {
	r     *io.PipeReader
	w     *io.PipeWriter
	close func()
}

func (p *pipeConn) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeConn) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeConn) Close() error {
	_ = p.w.Close()
	_ = p.r.Close()
	if p.close != nil {
		p.close()
	}
	return nil
}
func (p *pipeConn) LocalAddr() net.Addr                { return dummyAddr("local") }
func (p *pipeConn) RemoteAddr() net.Addr               { return dummyAddr("remote") }
func (p *pipeConn) SetDeadline(time.Time) error        { return nil }
func (p *pipeConn) SetReadDeadline(time.Time) error    { return nil }
func (p *pipeConn) SetWriteDeadline(time.Time) error   { return nil }

type dummyAddr string

func (d dummyAddr) Network() string { return "pipe" }
func (d dummyAddr) String() string  { return string(d) }

func TestDialUnixBridgesConnectRPC(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "yapfa-dial-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	dataDir := filepath.Join(dir, "data")
	if err := os.Mkdir(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "sample.txt"), []byte("hello-uds"), 0o644); err != nil {
		t.Fatal(err)
	}
	sockPath := filepath.Join(dir, "a.sock")

	h, err := handler.New(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go func() {
		_ = service.NewClient(h.Instance()).StartOn(ctx, "unix://"+sockPath)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for {
		if _, err := os.Stat(sockPath); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for unix socket")
		}
		time.Sleep(10 * time.Millisecond)
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(dialCtx context.Context, _, _ string) (net.Conn, error) {
				stdinR, stdinW := io.Pipe()
				stdoutR, stdoutW := io.Pipe()
				bridgeCtx, bridgeCancel := context.WithCancel(dialCtx)
				go func() {
					err := dialUnix(bridgeCtx, sockPath, stdinR, stdoutW)
					_ = stdoutW.CloseWithError(err)
					_ = stdinR.Close()
				}()
				return &pipeConn{r: stdoutR, w: stdinW, close: bridgeCancel}, nil
			},
		},
	}

	conn := pkg.ConnectWithHttpClient("http://file-agent.local", httpClient)
	items, err := conn.List(ctx, "/")
	if err != nil {
		t.Fatalf("List through dialUnix failed: %v", err)
	}
	if len(items) != 1 || items[0].GetName() != "sample.txt" {
		t.Fatalf("unexpected items: %+v", items)
	}
	usage, err := conn.Usage(ctx)
	if err != nil {
		t.Fatalf("Usage through dialUnix failed: %v", err)
	}
	if usage.GetSize() == 0 {
		t.Fatalf("expected non-zero usage")
	}
}

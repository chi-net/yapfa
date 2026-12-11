package service

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chi-net/yapfa/internal/handler"
	"github.com/chi-net/yapfa/pkg"
)

func TestParseListenAddr(t *testing.T) {
	tests := []struct {
		raw     string
		wantNet string
		wantAdr string
		wantErr bool
	}{
		{"", "tcp", ":8080", false},
		{":9090", "tcp", ":9090", false},
		{"tcp://127.0.0.1:8080", "tcp", "127.0.0.1:8080", false},
		{"unix:///tmp/yapfa.sock", "unix", "/tmp/yapfa.sock", false},
		{"unix:/tmp/yapfa.sock", "unix", "/tmp/yapfa.sock", false},
		{"unix://", "", "", true},
		{"tcp://", "", "", true},
		{"http://:8080", "", "", true},
	}
	for _, tt := range tests {
		gotNet, gotAdr, err := parseListenAddr(tt.raw)
		if (err != nil) != tt.wantErr {
			t.Fatalf("parseListenAddr(%q) err=%v wantErr=%v", tt.raw, err, tt.wantErr)
		}
		if gotNet != tt.wantNet || gotAdr != tt.wantAdr {
			t.Fatalf("parseListenAddr(%q) = (%q, %q), want (%q, %q)", tt.raw, gotNet, gotAdr, tt.wantNet, tt.wantAdr)
		}
	}
}

func TestStartOnUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "yapfa-uds-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	dataDir := filepath.Join(dir, "data")
	if err := os.Mkdir(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "hello.txt"), []byte("world"), 0o644); err != nil {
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

	done := make(chan error, 1)
	go func() {
		done <- NewClient(h.Instance()).StartOn(ctx, "unix://"+sockPath)
	}()

	deadline := time.Now().Add(3 * time.Second)
	for {
		if info, statErr := os.Stat(sockPath); statErr == nil {
			if perm := info.Mode().Perm(); perm != 0o600 {
				t.Fatalf("socket perm = %o, want 0600", perm)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for unix socket")
		}
		time.Sleep(10 * time.Millisecond)
	}

	httpClient := &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
			},
			DisableKeepAlives: true,
		},
	}
	conn := pkg.ConnectWithHttpClient("http://file-agent.local", httpClient)
	items, err := conn.List(ctx, "/")
	if err != nil {
		t.Fatalf("List over unix socket failed: %v", err)
	}
	if len(items) != 1 || items[0].GetName() != "hello.txt" {
		t.Fatalf("unexpected items: %+v", items)
	}

	cancel()
	select {
	case serveErr := <-done:
		if serveErr != nil {
			t.Fatalf("StartOn returned error on graceful shutdown: %v", serveErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for shutdown")
	}

	if _, err := os.Stat(sockPath); !os.IsNotExist(err) {
		t.Fatalf("expected socket file to be removed on shutdown, err=%v", err)
	}
}

package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/chi-net/yapfa/gen/yapfa/v1"
	"github.com/chi-net/yapfa/gen/yapfa/v1/yapfa_v1connect"
)

func newTestClient(t *testing.T, base string) yapfa_v1connect.YAPFAClient {
	t.Helper()
	h, err := New(base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	mux := http.NewServeMux()
	path, rpcHandler := yapfa_v1connect.NewYAPFAHandler(h)
	mux.Handle(path, rpcHandler)
	server := httptest.NewUnstartedServer(mux)
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	return yapfa_v1connect.NewYAPFAClient(server.Client(), server.URL, connect.WithGRPC())
}

func uploadFile(ctx context.Context, client yapfa_v1connect.YAPFAClient, path string, data []byte, overwrite bool) (int64, error) {
	stream := client.Upload(ctx)
	if err := stream.Send(&v1.UploadRequest{Payload: &v1.UploadRequest_Meta{Meta: &v1.UploadMeta{
		Path: path, Size: int64(len(data)), Overwrite: overwrite,
	}}}); err != nil {
		return 0, err
	}
	if err := stream.Send(&v1.UploadRequest{Payload: &v1.UploadRequest_Data{Data: data}}); err != nil {
		return 0, err
	}
	response, err := stream.CloseAndReceive()
	if err != nil {
		return 0, err
	}
	return response.Msg.BytesWritten, nil
}

func downloadFile(ctx context.Context, client yapfa_v1connect.YAPFAClient, path string, offset int64) ([]byte, *v1.DownloadMeta, error) {
	stream, err := client.Download(ctx, connect.NewRequest(&v1.DownloadRequest{Path: path, Offset: offset, ChunkSize: 3}))
	if err != nil {
		return nil, nil, err
	}
	defer stream.Close()
	var data []byte
	var meta *v1.DownloadMeta
	for stream.Receive() {
		if m := stream.Msg().GetMeta(); m != nil {
			meta = m
		}
		data = append(data, stream.Msg().GetData()...)
	}
	return data, meta, stream.Err()
}

func requireFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("file %q = %q, want %q", path, got, want)
	}
}

func TestFileOperationsWithinRoot(t *testing.T) {
	base := t.TempDir()
	client := newTestClient(t, base)
	ctx := context.Background()
	if _, err := client.Mkdir(ctx, connect.NewRequest(&v1.MkdirRequest{Path: "/source/nested", Parents: true})); err != nil {
		t.Fatal(err)
	}
	data := []byte("normal file contents")
	written, err := uploadFile(ctx, client, "/source/nested/file.txt", data, false)
	if err != nil || written != int64(len(data)) {
		t.Fatalf("upload = %d, %v", written, err)
	}
	requireFile(t, filepath.Join(base, "source/nested/file.txt"), data)
	if _, err := uploadFile(ctx, client, "source/nested/file.txt", []byte("replacement"), false); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("non-overwriting upload = %v", err)
	}
	requireFile(t, filepath.Join(base, "source/nested/file.txt"), data)
	listed, err := client.List(ctx, connect.NewRequest(&v1.ListRequest{Path: "/source/nested"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(listed.Msg.Files) != 1 || listed.Msg.Files[0].Path != "/source/nested/file.txt" || listed.Msg.Files[0].Size != int64(len(data)) {
		t.Fatalf("unexpected listing: %v", listed.Msg.Files)
	}
	stat, err := client.Stat(ctx, connect.NewRequest(&v1.StatRequest{Path: "source/nested/file.txt"}))
	if err != nil || stat.Msg.File.IsDir || stat.Msg.File.Size != int64(len(data)) {
		t.Fatalf("unexpected stat: %v, %v", stat, err)
	}
	got, meta, err := downloadFile(ctx, client, "source/nested/file.txt", 7)
	if err != nil || !bytes.Equal(got, data[7:]) || meta == nil || meta.Size != int64(len(data)) || meta.Name != "file.txt" {
		t.Fatalf("download = %q, %v, %v", got, meta, err)
	}
	if _, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "source", To: "copy", Recursive: false})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("nonrecursive directory copy = %v", err)
	}
	if _, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "source", To: "copy", Recursive: true})); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "copy/nested/file.txt"), data)
	if _, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "source/nested/file.txt", To: "copy/nested/file.txt"})); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("non-overwriting copy = %v", err)
	}
	if _, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "copy", To: "moved"})); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "moved/nested/file.txt"), data)
	if _, err := os.Stat(filepath.Join(base, "copy")); !os.IsNotExist(err) {
		t.Fatalf("old directory remains: %v", err)
	}
	if _, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "source/nested/file.txt", To: "moved/nested/file.txt"})); connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Fatalf("non-overwriting move = %v", err)
	}
	if _, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "moved/nested/file.txt", To: "moved/renamed.txt"})); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "moved/renamed.txt"), data)
	if _, err := client.Delete(ctx, connect.NewRequest(&v1.DeleteRequest{Path: "moved/renamed.txt"})); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Delete(ctx, connect.NewRequest(&v1.DeleteRequest{Path: "source", Recursive: true})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "source")); !os.IsNotExist(err) {
		t.Fatalf("deleted directory remains: %v", err)
	}
}

func TestRelativeSymlinkWithinRoot(t *testing.T) {
	base := t.TempDir()
	if err := os.Mkdir(filepath.Join(base, "real"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(base, "alias")); err != nil {
		t.Fatal(err)
	}
	client := newTestClient(t, base)
	ctx := context.Background()
	data := []byte("linked file")
	if _, err := uploadFile(ctx, client, "alias/file.txt", data, false); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "real/file.txt"), data)
	got, _, err := downloadFile(ctx, client, "alias/file.txt", 0)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("linked download = %q, %v", got, err)
	}
	stat, err := client.Stat(ctx, connect.NewRequest(&v1.StatRequest{Path: "alias/file.txt"}))
	if err != nil || stat.Msg.File.Size != int64(len(data)) {
		t.Fatalf("linked stat = %v, %v", stat, err)
	}
	listed, err := client.List(ctx, connect.NewRequest(&v1.ListRequest{Path: "alias"}))
	if err != nil || len(listed.Msg.Files) != 1 || listed.Msg.Files[0].Name != "file.txt" {
		t.Fatalf("linked list = %v, %v", listed, err)
	}
	if _, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "alias", To: "copy", Recursive: true})); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "copy/file.txt"), data)
	if _, err := client.Mkdir(ctx, connect.NewRequest(&v1.MkdirRequest{Path: "alias/nested"})); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "alias/file.txt", To: "alias/nested/moved.txt"})); err != nil {
		t.Fatal(err)
	}
	requireFile(t, filepath.Join(base, "real/nested/moved.txt"), data)
	if _, err := client.Delete(ctx, connect.NewRequest(&v1.DeleteRequest{Path: "alias/nested", Recursive: true})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "real/nested")); !os.IsNotExist(err) {
		t.Fatalf("linked delete did not remove target directory: %v", err)
	}
}

func TestPathsOutsideRootAreRejected(t *testing.T) {
	parent := t.TempDir()
	base := filepath.Join(parent, "data")
	outside := filepath.Join(parent, "outside")
	for _, path := range []string{base, outside} {
		if err := os.Mkdir(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	data := []byte("outside fixture")
	if err := os.WriteFile(filepath.Join(outside, "file.txt"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "inside.txt"), []byte("inside fixture"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside", filepath.Join(base, "outside-link")); err != nil {
		t.Fatal(err)
	}
	client := newTestClient(t, base)
	ctx := context.Background()
	checks := []struct {
		name string
		call func() error
	}{
		{"List", func() error {
			_, err := client.List(ctx, connect.NewRequest(&v1.ListRequest{Path: "../outside"}))
			return err
		}},
		{"Stat", func() error {
			_, err := client.Stat(ctx, connect.NewRequest(&v1.StatRequest{Path: "../outside/file.txt"}))
			return err
		}},
		{"Download", func() error { _, _, err := downloadFile(ctx, client, "../outside/file.txt", 0); return err }},
		{"Upload", func() error { _, err := uploadFile(ctx, client, "../outside/new.txt", []byte("new"), true); return err }},
		{"Delete", func() error {
			_, err := client.Delete(ctx, connect.NewRequest(&v1.DeleteRequest{Path: "../outside", Recursive: true}))
			return err
		}},
		{"MoveSource", func() error {
			_, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "../outside/file.txt", To: "moved.txt"}))
			return err
		}},
		{"MoveDestination", func() error {
			_, err := client.Move(ctx, connect.NewRequest(&v1.MoveRequest{From: "inside.txt", To: "../outside/moved.txt"}))
			return err
		}},
		{"CopySource", func() error {
			_, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "../outside/file.txt", To: "copied.txt"}))
			return err
		}},
		{"CopyDestination", func() error {
			_, err := client.Copy(ctx, connect.NewRequest(&v1.CopyRequest{From: "inside.txt", To: "../outside/copied.txt"}))
			return err
		}},
		{"Mkdir", func() error {
			_, err := client.Mkdir(ctx, connect.NewRequest(&v1.MkdirRequest{Path: "../outside/newdir", Parents: true}))
			return err
		}},
		{"SymlinkStat", func() error {
			_, err := client.Stat(ctx, connect.NewRequest(&v1.StatRequest{Path: "outside-link/file.txt"}))
			return err
		}},
		{"SymlinkUpload", func() error {
			_, err := uploadFile(ctx, client, "outside-link/new.txt", []byte("new"), true)
			return err
		}},
		{"SymlinkDelete", func() error {
			_, err := client.Delete(ctx, connect.NewRequest(&v1.DeleteRequest{Path: "outside-link/file.txt"}))
			return err
		}},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			if err := check.call(); err == nil {
				t.Fatal("outside-root path accepted")
			}
		})
	}
	requireFile(t, filepath.Join(outside, "file.txt"), data)
	requireFile(t, filepath.Join(base, "inside.txt"), []byte("inside fixture"))
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 || entries[0].Name() != "file.txt" {
		t.Fatalf("outside directory changed: %v, %v", entries, err)
	}
}

func TestUsageAllocatedBlocksAndHardLinks(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "file"), bytes.Repeat([]byte("a"), 16384), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(base, "file"), filepath.Join(base, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", filepath.Join(base, "symlink")); err != nil {
		t.Fatal(err)
	}
	var want uint64
	for _, name := range []string{".", "file", "symlink"} {
		info, err := os.Lstat(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		want += uint64(info.Sys().(*syscall.Stat_t).Blocks) * 512
	}
	client := newTestClient(t, base)
	usage, err := client.Usage(context.Background(), connect.NewRequest(&v1.UsageRequest{}))
	if err != nil || usage.Msg.Size != want {
		t.Fatalf("usage = %v, %v, want %d allocated bytes", usage, err, want)
	}
}

func TestRootInitializationAndClose(t *testing.T) {
	base := t.TempDir()
	if h, err := New(filepath.Join(base, "missing")); err == nil {
		_ = h.Close()
		t.Fatal("missing data root accepted")
	}
	h, err := New(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Stat(context.Background(), connect.NewRequest(&v1.StatRequest{Path: "/"})); err == nil {
		t.Fatal("closed root remained usable")
	}
}

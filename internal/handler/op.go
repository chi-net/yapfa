package handler

import (
	"context"
	"io"
	"io/fs"
	"os"

	"connectrpc.com/connect"
	v1 "github.com/chi-net/yapfa/gen/yapfa/v1"
)

func (h *Handler) Delete(ctx context.Context, req *connect.Request[v1.DeleteRequest]) (*connect.Response[v1.DeleteResponse], error) {
	target := relativePath(req.Msg.Path)
	var err error

	if req.Msg.Recursive {
		err = h.root.RemoveAll(target)
	} else {
		err = h.root.Remove(target)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.DeleteResponse{Success: true}), nil
}

func (h *Handler) Move(ctx context.Context, req *connect.Request[v1.MoveRequest]) (*connect.Response[v1.MoveResponse], error) {
	from := relativePath(req.Msg.From)
	to := relativePath(req.Msg.To)

	if !req.Msg.Overwrite {
		if _, err := h.root.Stat(to); err == nil {
			return nil, connect.NewError(connect.CodeAlreadyExists, nil)
		}
	}

	if err := h.root.Rename(from, to); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.MoveResponse{Success: true}), nil
}

func (h *Handler) Copy(ctx context.Context, req *connect.Request[v1.CopyRequest]) (*connect.Response[v1.CopyResponse], error) {
	from := relativePath(req.Msg.From)
	to := relativePath(req.Msg.To)

	if err := h.copyPath(from, to, req.Msg.Recursive, req.Msg.Overwrite); err != nil {
		return nil, err
	}

	return connect.NewResponse(&v1.CopyResponse{Success: true}), nil
}

func (h *Handler) Mkdir(ctx context.Context, req *connect.Request[v1.MkdirRequest]) (*connect.Response[v1.MkdirResponse], error) {
	target := relativePath(req.Msg.Path)
	var err error

	if req.Msg.Parents {
		err = h.root.MkdirAll(target, 0755)
	} else {
		err = h.root.Mkdir(target, 0755)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.MkdirResponse{Success: true}), nil
}

// copyPath 递归复制文件或目录
func (h *Handler) copyPath(from, to string, recursive, overwrite bool) error {
	info, err := h.root.Stat(from)
	if err != nil {
		return connect.NewError(connect.CodeNotFound, err)
	}

	if info.IsDir() {
		if !recursive {
			return connect.NewError(connect.CodeInvalidArgument, nil)
		}
		return h.copyDir(from, to, overwrite)
	}
	return h.copyFile(from, to, overwrite)
}

func (h *Handler) copyFile(from, to string, overwrite bool) error {
	src, err := h.root.Open(from)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	defer src.Close()

	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !overwrite {
		flags |= os.O_EXCL
	}
	dst, err := h.root.OpenFile(to, flags, 0666)
	if err != nil {
		if os.IsExist(err) {
			return connect.NewError(connect.CodeAlreadyExists, err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	return nil
}

func (h *Handler) copyDir(from, to string, overwrite bool) error {
	if err := h.root.MkdirAll(to, 0755); err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}

	entries, err := fs.ReadDir(h.root.FS(), from)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}

	for _, entry := range entries {
		srcPath := from + "/" + entry.Name()
		dstPath := to + "/" + entry.Name()
		if err := h.copyPath(srcPath, dstPath, true, overwrite); err != nil {
			return err
		}
	}
	return nil
}

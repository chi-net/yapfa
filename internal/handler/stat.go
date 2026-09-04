package handler

import (
	"context"
	"os"

	"connectrpc.com/connect"
	v1 "github.com/chi-net/yapfa/gen/yapfa/v1"
	"golang.org/x/sys/unix"
)

func (h *Handler) Stat(ctx context.Context, req *connect.Request[v1.StatRequest]) (*connect.Response[v1.StatResponse], error) {
	target, err := h.safePath(req.Msg.Path)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.StatResponse{
		File: fileInfoFromOS(info.Name(), req.Msg.Path, info),
	}), nil
}

func (h *Handler) Usage(ctx context.Context, req *connect.Request[v1.UsageRequest]) (*connect.Response[v1.UsageInfo], error) {
	var stat unix.Statfs_t

	if err := unix.Statfs(h.base, &stat); err != nil {
		return &connect.Response[v1.UsageInfo]{}, err
	}

	bsize := uint64(stat.Bsize)
	used := (stat.Blocks - stat.Bfree) * bsize
	return &connect.Response[v1.UsageInfo]{
		Msg: &v1.UsageInfo{
			Size: used,
		},
	}, nil
}

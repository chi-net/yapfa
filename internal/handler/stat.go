package handler

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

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
	var used uint64

	// 避免 hard link 指向同一个 inode 时重复统计。
	seen := make(map[[2]uint64]struct{})

	err := filepath.WalkDir(h.base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		var stat unix.Stat_t
		if err := unix.Lstat(path, &stat); err != nil {
			return err
		}

		// st_blocks 的单位固定是 512 bytes，
		// 这里统计的是实际磁盘占用，而不是文件逻辑大小。
		if stat.Nlink > 1 {
			key := [2]uint64{
				uint64(stat.Dev),
				stat.Ino,
			}

			if _, ok := seen[key]; ok {
				return nil
			}
			seen[key] = struct{}{}
		}

		used += uint64(stat.Blocks) * 512
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &connect.Response[v1.UsageInfo]{
		Msg: &v1.UsageInfo{
			Size: used,
		},
	}, nil
}

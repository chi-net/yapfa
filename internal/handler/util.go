package handler

import "strings"

// relativePath 保留虚拟根路径（/），不清理 .. 或符号链接；边界由 os.Root 在操作时保证。
func relativePath(path string) string {
	path = strings.TrimLeft(path, "/")
	if path == "" {
		return "."
	}
	return path
}

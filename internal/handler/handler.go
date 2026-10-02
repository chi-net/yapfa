package handler

import (
	"os"

	"github.com/chi-net/yapfa/gen/yapfa/v1/yapfa_v1connect"
)

type Handler struct {
	root *os.Root
}

func New(base string) (*Handler, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	return &Handler{root: root}, nil
}

func (h *Handler) Close() error {
	return h.root.Close()
}

func (h *Handler) Instance() yapfa_v1connect.YAPFAHandler {
	return h
}

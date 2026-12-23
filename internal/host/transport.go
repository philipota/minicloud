package host

import (
	"context"
	"io/fs"
	"net"
)

// Transport abstracts host-level file, process, and network operations so
// callers can target either the local machine or a remote host.
type Transport interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
	ReadFile(ctx context.Context, path string) ([]byte, error)
	WriteFile(ctx context.Context, path string, data []byte, mode fs.FileMode) error
	Remove(ctx context.Context, path string) error
	RemoveAll(ctx context.Context, path string) error
	MkdirAll(ctx context.Context, path string, mode fs.FileMode) error
	Readlink(ctx context.Context, path string) (string, error)
	Symlink(ctx context.Context, target, link string) error
	Rename(ctx context.Context, oldPath, newPath string) error
	Exists(ctx context.Context, path string) (bool, error)
	Dial(ctx context.Context, network, address string) (net.Conn, error)
	Close() error
}

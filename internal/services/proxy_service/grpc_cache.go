package proxyservice

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/josexy/flowlens/internal/pkg/fs"
)

const (
	grpcClientCache = "grpc-client-cache"
	grpcReaderCache = "grpc-reader-cache"
)

// Live results and history readers share the profile. A read-only result may
// have no open handles at all, so a directory lease must outlive its writers.
var grpcCacheDirs = struct {
	sync.Mutex
	live map[string]bool
}{live: make(map[string]bool)}

// Each new result gets a fresh UUID. Publish it before the directory becomes
// visible to a concurrent sweep and drop it only after removal has finished.
func openGRPCCacheDir(dir string) error {
	grpcCacheDirs.Lock()
	grpcCacheDirs.live[dir] = true
	grpcCacheDirs.Unlock()
	err := fs.EnsurePrivateDir(dir)
	if err != nil {
		releaseGRPCCacheDir(dir)
	}
	return err
}

func releaseGRPCCacheDir(dir string) {
	grpcCacheDirs.Lock()
	delete(grpcCacheDirs.live, dir)
	grpcCacheDirs.Unlock()
}

func removeGRPCCacheDir(dir string) error {
	defer releaseGRPCCacheDir(dir)
	return os.RemoveAll(dir)
}

func clearUnusedGRPCCaches(base string) error {
	inUse := func(path string) bool {
		grpcCacheDirs.Lock()
		defer grpcCacheDirs.Unlock()
		return grpcCacheDirs.live[path]
	}
	return errors.Join(
		removeStaleSessions(filepath.Join(base, grpcClientCache), inUse),
		removeStaleSessions(filepath.Join(base, grpcReaderCache), inUse),
	)
}

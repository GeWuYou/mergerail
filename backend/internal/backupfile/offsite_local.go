package backupfile

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// LocalBackend implements OffsiteBackend against a local directory (NFS mount or test stub).
type LocalBackend struct {
	rootDir string
}

// Name returns "local".
func (b *LocalBackend) Name() string { return "local" }

// Put writes key atomically inside rootDir.
func (b *LocalBackend) Put(_ context.Context, key string, r io.Reader, _ int64) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	dst := filepath.Join(b.rootDir, filepath.FromSlash(cleanKey))
	return writeFileAtomic(dst, data, 0o600)
}

// Get opens key from rootDir for reading.
func (b *LocalBackend) Get(_ context.Context, key string) (io.ReadCloser, error) {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return nil, err
	}
	target := filepath.Join(b.rootDir, filepath.FromSlash(cleanKey))
	return os.Open(target) //nolint:gosec // G304: key sanitized against path traversal
}

// List walks rootDir and returns objects matching prefix, sorted newest-first.
func (b *LocalBackend) List(_ context.Context, prefix string) ([]domain.OffsiteBackupObject, error) {
	normPrefix := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	out := make([]domain.OffsiteBackupObject, 0)
	err := filepath.WalkDir(b.rootDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, os.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		if obj, ok := b.localDirEntryObject(p, d, normPrefix); ok {
			out = append(out, obj)
		}
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sortOffsiteObjectsNewestFirst(out)
	return out, nil
}

func (b *LocalBackend) localDirEntryObject(p string, d fs.DirEntry, normPrefix string) (domain.OffsiteBackupObject, bool) {
	rel, err := filepath.Rel(b.rootDir, p)
	if err != nil {
		return domain.OffsiteBackupObject{}, false
	}
	relPosix := filepath.ToSlash(rel)
	if normPrefix != "" && !strings.HasPrefix(relPosix, normPrefix) {
		return domain.OffsiteBackupObject{}, false
	}
	info, err := d.Info()
	if err != nil || !info.Mode().IsRegular() {
		return domain.OffsiteBackupObject{}, false
	}
	return domain.OffsiteBackupObject{
		Key:          relPosix,
		SizeBytes:    info.Size(),
		LastModified: info.ModTime().UTC(),
	}, true
}

// Delete removes key from rootDir.
func (b *LocalBackend) Delete(_ context.Context, key string) error {
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(b.rootDir, filepath.FromSlash(cleanKey)))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

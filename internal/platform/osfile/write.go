package osfile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
)

// Create makes a new, empty file at path in place of a leftover, owned like its folder. Root writes for a service here,
// in a folder that is the service's own, so it never opens what is already there: a link could name any file.
func Create(path string, mode os.FileMode) (*os.File, error) {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return nil, err
	}
	if err := ownLikeFolder(f, filepath.Dir(path)); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// WriteFile writes body to path so that a stop, a power cut or a full disk leaves the old file or the new one, never
// part of either.
func WriteFile(path string, body []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	f, err := Create(tmp, mode)
	if err != nil {
		return err
	}
	_, werr := f.Write(body)
	if err := errors.Join(werr, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

// SyncDir flushes a directory, so a rename inside it survives a power cut; Windows has no such call.
func SyncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

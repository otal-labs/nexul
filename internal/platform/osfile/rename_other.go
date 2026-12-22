//go:build !linux

package osfile

import "errors"

func renameNew(string, string) error { return errors.ErrUnsupported }

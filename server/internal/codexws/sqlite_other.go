//go:build !windows

package codexws

import "errors"

func hasRow(path, query string) (bool, error) {
	return false, errors.ErrUnsupported
}

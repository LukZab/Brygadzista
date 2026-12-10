//go:build !linux

package bot

import "errors"

func diskFree(path string) (free, total uint64, err error) {
	return 0, 0, errors.New("nieobsługiwane na tym systemie")
}

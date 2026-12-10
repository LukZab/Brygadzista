//go:build linux

package bot

import "syscall"

// diskFree zwraca wolne i całkowite bajty systemu plików zawierającego path.
func diskFree(path string) (free, total uint64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize), nil
}

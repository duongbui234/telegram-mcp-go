//go:build unix

package files

import (
	"os"
	"syscall"
)

func privateOwner(_ *os.File, st os.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(s.Uid) == os.Getuid() && st.Mode().Perm()&0077 == 0
}

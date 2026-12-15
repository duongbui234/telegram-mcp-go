//go:build !unix && !windows

package files

import "os"

// Local grants require verifiable a platform ownership check.
func privateOwner(*os.File, os.FileInfo) bool { return false }

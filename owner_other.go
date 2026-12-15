//go:build !unix && !windows

package main

import "os"

// Local grants require verifiable a platform ownership check.
func privateOwner(*os.File, os.FileInfo) bool { return false }

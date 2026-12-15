//go:build !unix

package main

import "os"

// Local grants require verifiable Unix ownership and mode bits.
func privateOwner(os.FileInfo) bool { return false }

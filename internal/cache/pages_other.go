//go:build !linux

package cache

import "os"

// dropPages is Linux only (see pages_linux.go).
func dropPages(src, dst *os.File, off, n int64) {}

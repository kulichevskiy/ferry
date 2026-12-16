//go:build !windows

package main

import (
	"fmt"
	"os"
	"syscall"
)

func fileIdentity(p string) string {
	st, e := os.Lstat(p)
	if e != nil {
		return ""
	}
	id := st.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", id.Dev, id.Ino)
}

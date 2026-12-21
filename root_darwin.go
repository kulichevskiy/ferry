package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Read both the inode and the volume UUID from the opened directory. A
// macOS device number can change on reboot even for the startup volume.
func volumeIdentity(root *os.Root) string {
	dir, err := root.Open(".")
	if err != nil {
		return ""
	}
	defer dir.Close()
	st, err := dir.Stat()
	if err != nil {
		return ""
	}
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Volattr: unix.ATTR_VOL_INFO | unix.ATTR_VOL_UUID}
	// fgetattrlist packs a uint32 length followed by the requested UUID.
	// Use the Darwin syscall so release builds also work with CGO disabled.
	var buf [20]byte
	_, _, errno := syscall.Syscall6(unix.SYS_FGETATTRLIST, dir.Fd(),
		uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	runtime.KeepAlive(dir)
	uuid := [16]byte(buf[4:])
	if errno != 0 || binary.NativeEndian.Uint32(buf[:4]) != uint32(len(buf)) || uuid == [16]byte{} {
		return ""
	}
	return fmt.Sprintf("volume:%x:%d", uuid, st.Sys().(*syscall.Stat_t).Ino)
}

//go:build !windows

package main

import (
	"net"
	"os"
	"syscall"
)

func ownedByMe(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// detachAttr starts the headless server in its own session, so it keeps
// running after the shell that started it exits.
func detachAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// listenPrivate creates the socket with mode 0600 from the start.
func listenPrivate(p string) (net.Listener, error) {
	old := syscall.Umask(0o177)
	defer syscall.Umask(old)
	return net.Listen("unix", p)
}

// peerIsMe checks, on Linux, that the server behind the socket runs as us.
func peerIsMe(c net.Conn) bool { return peerUID(c) == -1 || peerUID(c) == os.Getuid() }

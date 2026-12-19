package main

import (
	"net"
	"os"
	"syscall"
)

// The folder is under the user's own temp folder, which Windows already
// restricts to the user.
func ownedByMe(os.FileInfo) bool { return true }

func detachAttr() *syscall.SysProcAttr {
	const detachedProcess = 0x00000008
	return &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}

func listenPrivate(p string) (net.Listener, error) { return net.Listen("unix", p) }

func peerIsMe(net.Conn) bool { return true }

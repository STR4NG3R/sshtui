//go:build !linux && !windows

package main

import "net"

// peerUID is only implemented on Linux; elsewhere the folder checks apply.
func peerUID(net.Conn) int { return -1 }

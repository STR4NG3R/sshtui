//go:build !windows

package main

import "testing"

func TestRequireLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:2222": true, "[::1]:2222": true, "localhost:2222": true,
		"0.0.0.0:2222": false, ":2222": false, "[::]:2222": false, "192.168.1.5:2222": false, "example.com:22": false,
	} {
		if err := requireLoopback(addr); (err == nil) != ok {
			t.Errorf("%s: err=%v, want ok=%v", addr, err, ok)
		}
	}
}

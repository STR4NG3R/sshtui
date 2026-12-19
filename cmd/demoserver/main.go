//go:build !windows

// Command demoserver is a local SSH server used by demo.sh. It accepts any
// user (password "secret" or none) and starts bash in a sandbox directory with
// a prompt "user@demo". It is for demos only: the shell runs on this machine,
// so it only listens on loopback addresses.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/creack/pty"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:2222", "listen address")
	dir := flag.String("dir", ".", "working directory of the shells")
	flag.Parse()
	abs, _ := filepath.Abs(*dir)

	// This server hands out shells without real authentication: never let it
	// listen on anything but the loopback interface.
	if err := requireLoopback(*addr); err != nil {
		log.Fatal(err)
	}

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	cfg := &ssh.ServerConfig{
		NoClientAuth: true,
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if string(pw) == "secret" {
				return nil, nil
			}
			return nil, fmt.Errorf("bad password")
		},
	}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go serve(c, cfg, abs)
	}
}

func serve(c net.Conn, cfg *ssh.ServerConfig, dir string) {
	conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go session(ch, creqs, conn.User(), dir)
	}
}

func session(ch ssh.Channel, reqs <-chan *ssh.Request, user, dir string) {
	var f *os.File
	cols, rows := uint32(80), uint32(24)
	for r := range reqs {
		switch r.Type {
		case "pty-req":
			// string term, uint32 cols, uint32 rows, ...
			if len(r.Payload) >= 4 {
				n := binary.BigEndian.Uint32(r.Payload)
				if p := r.Payload[4+n:]; len(p) >= 8 {
					cols, rows = binary.BigEndian.Uint32(p), binary.BigEndian.Uint32(p[4:])
				}
			}
			_ = r.Reply(true, nil)
		case "window-change":
			if len(r.Payload) >= 8 {
				cols, rows = binary.BigEndian.Uint32(r.Payload), binary.BigEndian.Uint32(r.Payload[4:])
				if f != nil {
					_ = pty.Setsize(f, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
				}
			}
			_ = r.Reply(false, nil)
		case "shell":
			_ = r.Reply(true, nil)
			cmd := exec.Command("bash", "--norc", "--noprofile", "-i")
			cmd.Dir = dir
			ps1 := fmt.Sprintf(`\[\e[1;32m\]%s@demo\[\e[0m\]:\[\e[1;34m\]\w\[\e[0m\]$ `, user)
			cmd.Env = []string{
				"TERM=xterm-256color", "HOME=" + dir, "USER=" + user, "PS1=" + ps1, "SHELL=/bin/bash",
				"PATH=" + filepath.Join(dir, "bin") + ":/usr/local/bin:/usr/bin:/bin",
				"LANG=C.UTF-8", "HISTFILE=/dev/null",
			}
			var err error
			f, err = pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
			if err != nil {
				_ = ch.Close()
				return
			}
			go func() {
				_, _ = io.Copy(f, ch)
				// The client closed the session: end the shell too, or it
				// would stay running with nobody attached.
				_ = cmd.Process.Kill()
			}()
			go func() {
				_, _ = io.Copy(ch, f)
				_ = cmd.Wait()
				_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
				_ = ch.Close()
			}()
		case "exec":
			// sshtui asks for the login shell ("basename $SHELL") and runs
			// sudo through exec; the demo just runs the command with bash.
			if len(r.Payload) < 4 {
				_ = r.Reply(false, nil)
				continue
			}
			n := binary.BigEndian.Uint32(r.Payload)
			if int(n) > len(r.Payload)-4 {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			cmd := exec.Command("bash", "--norc", "--noprofile", "-c", string(r.Payload[4:4+n]))
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + dir, "USER=" + user, "SHELL=/bin/bash", "LANG=C.UTF-8",
				"PATH=" + filepath.Join(dir, "bin") + ":/usr/local/bin:/usr/bin:/bin"}
			cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
			go func() {
				code := byte(0)
				if err := cmd.Run(); err != nil {
					code = 1
				}
				_, _ = ch.SendRequest("exit-status", false, []byte{0, 0, 0, code})
				_ = ch.Close()
			}()
		case "subsystem":
			// SFTP, so file copy, move, delete and edit can be tried.
			if len(r.Payload) < 4 || string(r.Payload[4:]) != "sftp" {
				_ = r.Reply(false, nil)
				continue
			}
			_ = r.Reply(true, nil)
			go func() {
				if srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(dir)); err == nil {
					_ = srv.Serve()
				}
				_ = ch.Close()
			}()
		default:
			_ = r.Reply(false, nil)
		}
	}
}

// requireLoopback rejects listen addresses reachable from other machines.
func requireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("refusing to listen on %q: the demo server has no real authentication, use a loopback address such as 127.0.0.1", addr)
	}
	return nil
}

package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// startTestServer runs a minimal SSH server accepting user "u" / password "secret".
func startTestServer(t *testing.T) (host string, port int) {
	h, p, _ := startTestServerKeys(t)
	return h, p
}

// startTestServerKeys runs a server with an Ed25519 and an ECDSA host key and
// returns the Ed25519 public key.
func startTestServerKeys(t *testing.T) (host string, port int, edPub ssh.PublicKey) {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(priv)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ecSigner, _ := ssh.NewSignerFromKey(ec)
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if c.User() == "u" && string(pw) == "secret" {
			return nil, nil
		}
		return nil, io.EOF
	}}
	cfg.AddHostKey(ecSigner) // Go clients prefer ECDSA over Ed25519
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for nc := range chans {
					ch, creqs, _ := nc.Accept()
					go func() {
						for r := range creqs {
							switch r.Type {
							case "pty-req", "window-change":
								r.Reply(true, nil)
							case "shell":
								r.Reply(true, nil)
								cmd := exec.Command("sh", "-c", `echo READY; while read l; do echo "$l"; [ "$l" = quit ] && exit 0; done`)
								cmd.Stdout = ch
								in, _ := cmd.StdinPipe()
								go io.Copy(in, ch)
								go func() {
									_ = cmd.Run()
									ch.SendRequest("exit-status", false, []byte{0, 0, 0, 0})
									ch.Close()
								}()
							case "exec":
								// "sh -c" the command; tests put a fake sudo first in PATH.
								r.Reply(true, nil)
								n := int(r.Payload[0])<<24 | int(r.Payload[1])<<16 | int(r.Payload[2])<<8 | int(r.Payload[3])
								cmd := exec.Command("sh", "-c", string(r.Payload[4:4+n]))
								cmd.Dir = os.Getenv("HOME")
								cmd.Stdout, cmd.Stderr = ch, ch.Stderr()
								in, _ := cmd.StdinPipe()
								go func() { io.Copy(in, ch); in.Close() }()
								go func() {
									code := byte(0)
									if err := cmd.Run(); err != nil {
										code = 1
									}
									ch.SendRequest("exit-status", false, []byte{0, 0, 0, code})
									ch.Close()
								}()
							case "subsystem":
								if len(r.Payload) >= 4 && string(r.Payload[4:]) == "sftp" {
									r.Reply(true, nil)
									go func() {
										srv, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(os.Getenv("HOME")))
										if err == nil {
											_ = srv.Serve()
										}
										ch.Close()
									}()
								} else {
									r.Reply(false, nil)
								}
							default:
								r.Reply(false, nil)
							}
						}
					}()
				}
			}()
		}
	}()
	a := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", a.Port, signer.PublicKey()
}

func waitFor(t *testing.T, p *Pane, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(strings.Join(p.RenderLines(false), "\n"), want) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %q; screen:\n%s", want, strings.Join(p.RenderLines(false), "\n"))
}

func TestPaneConnectsWithPassword(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	host, port := startTestServer(t)
	p := &Pane{HostID: "x"}
	p.Resize(60, 10)
	ends := make(chan paneEndMsg, 1)
	p.Connect(Host{Name: "t", Addr: host, Port: port, User: "u"}, "secret", func(m any) { ends <- m.(paneEndMsg) })
	waitFor(t, p, "READY")
	if p.State() != PaneConnected {
		t.Fatal("expected connected state")
	}
	p.emu().SendText("hello world\n")
	waitFor(t, p, "hello world")
	p.Write([]byte("quit\n"))
	select {
	case e := <-ends:
		if e.err != nil {
			t.Fatalf("clean exit expected, got %v", e.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("session did not end")
	}
}

func TestPaneWrongPassword(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	host, port := startTestServer(t)
	p := &Pane{}
	ends := make(chan paneEndMsg, 1)
	p.Connect(Host{Addr: host, Port: port, User: "u"}, "bad", func(m any) { ends <- m.(paneEndMsg) })
	select {
	case e := <-ends:
		if e.err == nil {
			t.Fatal("expected auth error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

func TestVaultRoundTrip(t *testing.T) {
	v := &Vault{}
	if _, err := v.Encrypt("x"); err == nil {
		t.Fatal("locked vault must refuse")
	}
	k := make([]byte, 32)
	rand.Read(k)
	if err := v.SetKey(k); err != nil {
		t.Fatal(err)
	}
	enc, err := v.Encrypt("pässword")
	if err != nil || strings.Contains(enc, "ssword") {
		t.Fatalf("bad ciphertext %q %v", enc, err)
	}
	if got, err := v.Decrypt(enc); err != nil || got != "pässword" {
		t.Fatalf("got %q %v", got, err)
	}
	other := &Vault{}
	k2 := make([]byte, 32)
	rand.Read(k2)
	other.SetKey(k2)
	if _, err := other.Decrypt(enc); err == nil {
		t.Fatal("wrong key must fail")
	}
}

// Regression: known_hosts holds only the Ed25519 key, the server also has an
// ECDSA key. This used to fail with "knownhosts: key mismatch".
func TestKnownHostOtherKeyType(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	host, port, edPub := startTestServerKeys(t)
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	line := knownhosts.Line([]string{knownhosts.Normalize(fmt.Sprintf("%s:%d", host, port))}, edPub)
	os.WriteFile(filepath.Join(home, ".ssh", "known_hosts"), []byte(line+"\n"), 0o600)

	p := &Pane{}
	p.Resize(60, 10)
	p.Connect(Host{Addr: host, Port: port, User: "u"}, "secret", func(any) {})
	waitFor(t, p, "READY")
}

// A key that really changed must still be rejected.
func TestKnownHostRealMismatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	host, port, _ := startTestServerKeys(t)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	otherSigner, _ := ssh.NewSignerFromKey(other)
	os.MkdirAll(filepath.Join(home, ".ssh"), 0o700)
	line := knownhosts.Line([]string{knownhosts.Normalize(fmt.Sprintf("%s:%d", host, port))}, otherSigner.PublicKey())
	os.WriteFile(filepath.Join(home, ".ssh", "known_hosts"), []byte(line+"\n"), 0o600)

	p := &Pane{}
	ends := make(chan paneEndMsg, 1)
	p.Connect(Host{Addr: host, Port: port, User: "u"}, "secret", func(m any) { ends <- m.(paneEndMsg) })
	select {
	case e := <-ends:
		if e.err == nil || !strings.Contains(e.err.Error(), "mismatch") {
			t.Fatalf("expected key mismatch, got %v", e.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timeout")
	}
}

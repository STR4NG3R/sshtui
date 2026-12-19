//go:build !windows

package main

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// usesSudo reports whether the platform unlocks the vault through sudo.
const usesSudo = true

type unlockMsg struct {
	key []byte
	err error
}

func keyFilePath() string { return fmt.Sprintf("/etc/sshtui/%d.key", os.Getuid()) }

// The key lives in a root-owned (0600) file. This script runs as root: it
// prints the key, creating it first if it does not exist.
const keyScript = `f="$1"
if [ ! -f "$f" ]; then
  umask 077
  mkdir -p "$(dirname "$f")" || exit 1
  head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$f" || exit 1
fi
cat "$f"`

// sudoUnlockCmd suspends the TUI, asks sudo to authenticate the user and reads
// the vault key through it.
func sudoUnlockCmd() tea.Cmd {
	var out bytes.Buffer
	var c *exec.Cmd
	if os.Geteuid() == 0 {
		c = exec.Command("sh", "-c", keyScript, "sh", keyFilePath())
	} else {
		sudo, err := exec.LookPath("sudo")
		if err != nil {
			return func() tea.Msg { return unlockMsg{err: err} }
		}
		c = exec.Command(sudo, "-p", T("unlock.sudo")+"\n[sudo] password for %p: ",
			"sh", "-c", keyScript, "sh", keyFilePath())
	}
	c.Stdout = &out
	return tea.ExecProcess(c, func(err error) tea.Msg {
		if err != nil {
			return unlockMsg{err: err}
		}
		k, err := hex.DecodeString(strings.TrimSpace(out.String()))
		if err != nil || len(k) != 32 {
			return unlockMsg{err: fmt.Errorf("invalid key file %s", keyFilePath())}
		}
		return unlockMsg{key: k}
	})
}

// headlessUnlock reads the vault key without a terminal: it only works when
// sudo needs no password right now (a cached "sudo -v", or NOPASSWD).
func headlessUnlock() ([]byte, error) {
	var out bytes.Buffer
	var c *exec.Cmd
	if os.Geteuid() == 0 {
		c = exec.Command("sh", "-c", keyScript, "sh", keyFilePath())
	} else {
		c = exec.Command("sudo", "-n", "sh", "-c", keyScript, "sh", keyFilePath())
	}
	c.Stdout = &out
	if err := c.Run(); err != nil {
		return nil, err
	}
	k, err := hex.DecodeString(strings.TrimSpace(out.String()))
	if err != nil || len(k) != 32 {
		return nil, fmt.Errorf("invalid key file %s", keyFilePath())
	}
	return k, nil
}

// forgetSudo invalidates the cached sudo credentials so the next unlock asks
// for the password again.
func forgetSudo() {
	if os.Geteuid() == 0 {
		return
	}
	if sudo, err := exec.LookPath("sudo"); err == nil {
		_ = exec.Command(sudo, "-k").Run()
	}
}

// Master-password API is only meaningful on Windows.
func masterExists(dir string) bool                { return false }
func deriveMaster(dir, pw string) ([]byte, error) { return nil, fmt.Errorf("unsupported") }

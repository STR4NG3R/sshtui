//go:build windows

package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/crypto/scrypt"
)

// Windows has no sudo: the vault key is derived from a master password.
const usesSudo = false

type unlockMsg struct {
	key []byte
	err error
}

func sudoUnlockCmd() tea.Cmd { return nil }

func forgetSudo() {}

type masterFile struct {
	Salt  string `json:"salt"`
	Check string `json:"check"` // encrypted constant, proves the password is right
}

const checkText = "sshtui-vault-check"

func masterPath(dir string) string { return filepath.Join(dir, "vault.json") }

func masterExists(dir string) bool {
	_, err := os.Stat(masterPath(dir))
	return err == nil
}

func scryptKey(pw string, salt []byte) ([]byte, error) {
	return scrypt.Key([]byte(pw), salt, 1<<15, 8, 1, 32)
}

// deriveMaster derives the key from pw. On first use it creates vault.json.
func deriveMaster(dir, pw string) ([]byte, error) {
	if pw == "" {
		return nil, errors.New("empty password")
	}
	p := masterPath(dir)
	if !masterExists(dir) {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		key, err := scryptKey(pw, salt)
		if err != nil {
			return nil, err
		}
		v := &Vault{}
		_ = v.SetKey(key)
		chk, err := v.Encrypt(checkText)
		if err != nil {
			return nil, err
		}
		if err := writeJSON(p, masterFile{Salt: base64.StdEncoding.EncodeToString(salt), Check: chk}); err != nil {
			return nil, err
		}
		return key, nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var mf masterFile
	if err := json.Unmarshal(b, &mf); err != nil {
		return nil, err
	}
	salt, err := base64.StdEncoding.DecodeString(mf.Salt)
	if err != nil {
		return nil, err
	}
	key, err := scryptKey(pw, salt)
	if err != nil {
		return nil, err
	}
	v := &Vault{}
	_ = v.SetKey(key)
	if got, err := v.Decrypt(mf.Check); err != nil || got != checkText {
		return nil, errors.New("wrong master password")
	}
	return key, nil
}

// headlessUnlock: the master password needs a person to type it.
func headlessUnlock() ([]byte, error) {
	return nil, errors.New("the master password can not be asked without a terminal")
}

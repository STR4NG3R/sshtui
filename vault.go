package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
)

const vaultPrefix = "v1:"

// Vault encrypts/decrypts host passwords with AES-256-GCM. The 32-byte key is
// obtained through the platform unlock mechanism:
//   - Linux/macOS: a root-owned key file read through sudo (vault_unix.go)
//   - Windows: a key derived from a master password (vault_windows.go)
type Vault struct{ key []byte }

func (v *Vault) Unlocked() bool { return len(v.key) == 32 }

// Lock wipes the key from memory.
func (v *Vault) Lock() {
	for i := range v.key {
		v.key[i] = 0
	}
	v.key = nil
}

func (v *Vault) SetKey(k []byte) error {
	if len(k) != 32 {
		return errors.New("invalid key length")
	}
	v.key = append([]byte(nil), k...)
	return nil
}

func (v *Vault) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if !v.Unlocked() {
		return "", errors.New("vault locked")
	}
	gcm, err := newGCM(v.key)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return vaultPrefix + base64.StdEncoding.EncodeToString(ct), nil
}

func (v *Vault) Decrypt(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	if !v.Unlocked() {
		return "", errors.New("vault locked")
	}
	if !strings.HasPrefix(enc, vaultPrefix) {
		return "", errors.New("unknown format")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, vaultPrefix))
	if err != nil {
		return "", err
	}
	gcm, err := newGCM(v.key)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("ciphertext too short")
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

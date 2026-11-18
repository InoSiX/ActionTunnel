package main

// Encrypted storage. Every file the node keeps (node settings, site database,
// jobs, history) is sealed with AES-256-GCM. The data key is protected by the
// platform: DPAPI (machine scope) on Windows, a root-only key file elsewhere.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/crypto/argon2"
)

var magic = []byte("ATv2")

type Vault struct {
	dir string
	key []byte
}

func openVault(dir string) (*Vault, error) {
	kf := filepath.Join(dir, "vault.key")
	b, err := os.ReadFile(kf)
	if err == nil {
		k, err := unprotectKey(b)
		if err != nil {
			return nil, errors.New("cannot unlock the vault key: " + err.Error())
		}
		return &Vault{dir, k}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k := make([]byte, 32)
	rand.Read(k)
	pk, err := protectKey(k)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(kf, pk, 0o600); err != nil {
		return nil, err
	}
	return &Vault{dir, k}, nil
}

func seal(key, plain []byte) []byte {
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce)
	out := append(append([]byte{}, magic...), nonce...)
	return g.Seal(out, nonce, plain, magic)
}

func unseal(key, b []byte) ([]byte, error) {
	if len(b) < 4+12+16 || string(b[:4]) != string(magic) {
		return nil, errors.New("not an Action Tunnel sealed file")
	}
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	return g.Open(nil, b[4:16], b[16:], magic)
}

func (v *Vault) Save(name string, obj any) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	p := filepath.Join(v.dir, name)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, seal(v.key, b), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (v *Vault) Load(name string, obj any) error {
	b, err := os.ReadFile(filepath.Join(v.dir, name))
	if err != nil {
		return err
	}
	pl, err := unseal(v.key, b)
	if err != nil {
		return err
	}
	return json.Unmarshal(pl, obj)
}

// passKey derives a key from a passphrase (config export, user key wrapping).
func passKey(pass string, salt []byte) []byte {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()
	return argon2.IDKey([]byte(pass), salt, 3, 64*1024, 2, 32)
}

func sealWithPass(pass string, plain []byte) []byte {
	salt := make([]byte, 16)
	rand.Read(salt)
	return append(salt, seal(passKey(pass, salt), plain)...)
}

func unsealWithPass(pass string, b []byte) ([]byte, error) {
	if len(b) < 16 {
		return nil, errors.New("too short")
	}
	return unseal(passKey(pass, b[:16]), b[16:])
}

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
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

var magic = []byte("ATv2")

type Vault struct {
	dir   string
	key   []byte
	mu    sync.Mutex
	locks map[string]*sync.RWMutex
}

func (v *Vault) pathLock(name string) *sync.RWMutex {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.locks == nil {
		v.locks = map[string]*sync.RWMutex{}
	}
	lk := v.locks[name]
	if lk == nil {
		lk = &sync.RWMutex{}
		v.locks[name] = lk
	}
	return lk
}

func openVault(dir string) (*Vault, error) {
	kf := filepath.Join(dir, "vault.key")
	b, err := os.ReadFile(kf)
	if err == nil {
		k, err := unprotectKey(b)
		if err != nil {
			return nil, errors.New("cannot unlock the vault key: " + err.Error())
		}
		return &Vault{dir: dir, key: k}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, err
	}
	pk, err := protectKey(k)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(kf, pk, 0o600); err != nil {
		return nil, err
	}
	return &Vault{dir: dir, key: k}, nil
}

func sealErr(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	out := append(append([]byte{}, magic...), nonce...)
	return g.Seal(out, nonce, plain, magic), nil
}

func seal(key, plain []byte) []byte {
	out, err := sealErr(key, plain)
	if err != nil {
		panic(err)
	}
	return out
}

func unseal(key, b []byte) ([]byte, error) {
	if len(b) < 4+12+16 || string(b[:4]) != string(magic) {
		return nil, errors.New("not an Action Tunnel sealed file")
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	return g.Open(nil, b[4:16], b[16:], magic)
}

// Save writes a sealed file so that a crash or power cut at any moment leaves either the
// old or the new copy readable. 0.8.8: the new copy is flushed to the disk before it replaces
// the old one (a rename without that could leave an empty or garbled file after a blue screen:
// SiX-MegaServer's site.dat, 2026-12-08), and the copy it replaces is kept as name.bak, which
// Load falls back to.
func (v *Vault) Save(name string, obj any) error {
	b, err := json.Marshal(obj)
	if err != nil {
		return err
	}
	sealed, err := sealErr(v.key, b)
	if err != nil {
		return err
	}
	lk := v.pathLock(name)
	lk.Lock()
	defer lk.Unlock()
	p := filepath.Join(v.dir, name)
	tmp, err := writeTempSynced(filepath.Dir(p), filepath.Base(p)+".tmp-*", sealed)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); err == nil {
		os.Rename(p, p+".bak")
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// modTime is the file's modification time (zero if it cannot be read).
func modTime(p string) time.Time {
	if fi, err := os.Stat(p); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

// writeTempSynced writes data into a unique temp file in dir, flushes it to disk, and returns its path.
func writeTempSynced(dir, pattern string, data []byte) (string, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return "", err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	ok = true
	return tmp, nil
}

func (v *Vault) loadRaw(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return unseal(v.key, b)
}

// Load reads a sealed file. When it is damaged, the previous copy (name.bak) is used instead,
// if that one is good. When it is missing but a finished new copy (name.tmp) is there, the
// device stopped between the two renames of Save, and that copy is used. A file that was
// deleted on purpose stays deleted (its .bak is not brought back). The error is the file's own.
func (v *Vault) Load(name string, obj any) error {
	lk := v.pathLock(name)
	lk.RLock()
	defer lk.RUnlock()
	p := filepath.Join(v.dir, name)
	pl, err := v.loadRaw(p)
	if err == nil {
		return json.Unmarshal(pl, obj)
	}
	if errors.Is(err, os.ErrNotExist) {
		alts := []string{p + ".tmp"}
		if ms, gerr := filepath.Glob(p + ".tmp-*"); gerr == nil {
			// newest first: an older leftover may be from an earlier interrupted save
			sort.Slice(ms, func(i, j int) bool { return modTime(ms[i]).After(modTime(ms[j])) })
			alts = append(alts, ms...)
		}
		for _, alt := range alts {
			if bp, aerr := v.loadRaw(alt); aerr == nil && json.Unmarshal(bp, obj) == nil {
				log.Printf("%s could not be read (%v); using %s", name, err, filepath.Base(alt))
				return nil
			}
		}
		return err
	}
	if bp, aerr := v.loadRaw(p + ".bak"); aerr == nil && json.Unmarshal(bp, obj) == nil {
		log.Printf("%s could not be read (%v); using %s", name, err, filepath.Base(p+".bak"))
		return nil
	}
	return err
}

// passKey derives a key from a passphrase (config export, user key wrapping).
func passKey(pass string, salt []byte) []byte {
	argonSem <- struct{}{}
	defer func() { <-argonSem }()
	return argon2.IDKey([]byte(pass), salt, 3, 64*1024, 2, 32)
}

func sealWithPass(pass string, plain []byte) []byte {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	return append(salt, seal(passKey(pass, salt), plain)...)
}

func unsealWithPass(pass string, b []byte) ([]byte, error) {
	if len(b) < 16 {
		return nil, errors.New("too short")
	}
	return unseal(passKey(pass, b[:16]), b[16:])
}

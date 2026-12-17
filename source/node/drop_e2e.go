package main

// ---------- End-to-End Encryption (AES-256-GCM) for File Drop ----------
//
// Each upload or share link gets a 256-bit AES-GCM key placed in the URL #fragment
// (#<token>.<keyHex>). Because URL fragments are never transmitted in HTTP request lines
// or seen by tunnel proxies (Localtunnel, Cloudflare, Pinggy, Bore), tunnel providers
// only ever see AES-256-GCM ciphertext.

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
)

const (
	dropGCMNonceSize = 12
	dropGCMTagSize   = 16
	dropGCMOverhead  = dropGCMNonceSize + dropGCMTagSize
)

func dropGenE2EKey() string {
	return randHex(32) // 64 hex chars = 256-bit key
}

func dropParseE2EKey(keyHex string) ([]byte, error) {
	b, err := hex.DecodeString(keyHex)
	if err != nil || len(b) != 32 {
		return nil, errors.New("invalid E2E key")
	}
	return b, nil
}

func dropFragment(tok, e2eKey string) string {
	if e2eKey != "" {
		return tok + "." + e2eKey
	}
	return tok
}

// dropEncryptGCM encrypts plaintext with AES-256-GCM and prepends the 12-byte nonce.
func dropEncryptGCM(keyHex string, plaintext []byte) ([]byte, error) {
	key, err := dropParseE2EKey(keyHex)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, dropGCMNonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	out := make([]byte, dropGCMNonceSize, dropGCMNonceSize+len(plaintext)+dropGCMTagSize)
	copy(out, nonce)
	return gcm.Seal(out, nonce, plaintext, nil), nil
}

// dropDecryptGCM decrypts [12B nonce][ciphertext + 16B tag] produced by Web Crypto AES-256-GCM.
func dropDecryptGCM(keyHex string, sealed []byte) ([]byte, error) {
	if len(sealed) < dropGCMOverhead {
		return nil, errors.New("encrypted chunk too short")
	}
	key, err := dropParseE2EKey(keyHex)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := sealed[:dropGCMNonceSize]
	ct := sealed[dropGCMNonceSize:]
	return gcm.Open(nil, nonce, ct, nil)
}

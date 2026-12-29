package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// vault encrypts the tokens of projects. The key is a file beside the database,
// so a copy of the database alone reveals nothing; a copy of the whole data
// directory does.
type vault struct {
	path string
	mu   sync.Mutex
	aead cipher.AEAD
}

func (v *vault) open() (cipher.AEAD, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.aead != nil {
		return v.aead, nil
	}
	key, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, err
		}
		err = os.WriteFile(v.path, key, 0o600)
	}
	if err != nil {
		return nil, fmt.Errorf("the key for saved tokens is not available: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("the key for saved tokens is damaged: %w", err)
	}
	v.aead, err = cipher.NewGCM(block)
	return v.aead, err
}

func newVault(dataDir string) *vault { return &vault{path: filepath.Join(dataDir, "secret.key")} }

func (v *vault) seal(plain []byte) (string, error) {
	aead, err := v.open()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, plain, nil)), nil
}

func (v *vault) unseal(sealed string) ([]byte, error) {
	aead, err := v.open()
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < aead.NonceSize() {
		return nil, errors.New("a saved token is damaged; enter it again")
	}
	plain, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return nil, errors.New("a saved token cannot be decrypted with this key; enter it again")
	}
	return plain, nil
}

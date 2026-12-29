package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// SecretBoxPrefix marks AES-256-GCM encrypted column values so legacy plaintext rows
// remain readable transparently during rolling upgrades.
const SecretBoxPrefix = "enc:v1:"

// NotificationSecretMasterKeyName is the system_secrets key used to derive the
// AES-256-GCM encryption key for notification_channels.secret values at rest.
const NotificationSecretMasterKeyName = "notification_secret_key"

// GenerateRandomSecretKey returns a 256-bit cryptographically random base64url key.
func GenerateRandomSecretKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		return "", fmt.Errorf("generate secret key: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func secretBoxAEAD(masterKey string) (cipher.AEAD, error) {
	if strings.TrimSpace(masterKey) == "" {
		return nil, errors.New("master key is empty")
	}
	sum := sha256.Sum256([]byte("mergerail_secret_box_v1:" + masterKey))
	block, err := aes.NewCipher(sum[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// EncryptAtRest encrypts plaintext using AES-256-GCM and prefixes it with SecretBoxPrefix.
// Empty strings are returned unchanged.
func EncryptAtRest(masterKey, plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	gcm, err := secretBoxAEAD(masterKey)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return SecretBoxPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// DecryptAtRest decrypts a SecretBoxPrefix-encoded value using AES-256-GCM.
// Values without SecretBoxPrefix are returned verbatim for legacy plaintext compatibility.
func DecryptAtRest(masterKey, stored string) (string, error) {
	if stored == "" || !strings.HasPrefix(stored, SecretBoxPrefix) {
		return stored, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(stored, SecretBoxPrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted secret: %w", err)
	}
	gcm, err := secretBoxAEAD(masterKey)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("encrypted secret payload too short")
	}
	plain, err := gcm.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}

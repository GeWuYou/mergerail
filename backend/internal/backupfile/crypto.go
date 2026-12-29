package backupfile

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	envelopeMagic   = "MRBK"
	envelopeVersion = byte(1)
	saltSize        = 16
	gcmNonceSize    = 12
	dekSize         = 32
	wrappedDEKSize  = dekSize + 16 // AES-256-GCM tag = 16 bytes
	maxMetaBytes    = 64 << 10
)

// EnvelopeMeta holds authenticated metadata embedded inside an encrypted offsite backup envelope.
type EnvelopeMeta struct {
	Filename      string    `json:"filename"`
	CreatedAt     time.Time `json:"created_at"`
	PlaintextSize int64     `json:"plaintext_size"`
	SHA256Hex     string    `json:"sha256_hex"`
	KeyID         string    `json:"key_id,omitempty"`
}

// ComputeKeyID returns a non-secret 8-hex-character fingerprint identifying passphrase.
func ComputeKeyID(passphrase string) string {
	trimmed := strings.TrimSpace(passphrase)
	if trimmed == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("mrbk-kid:" + passphrase))
	return fmt.Sprintf("%x", sum[:4])
}

func deriveKEK(passphrase string, salt []byte) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("encryption key is required")
	}
	return hkdf.Key(sha256.New, []byte(passphrase), salt, "mergerail-offsite-backup-kek-v1", 32)
}

// EncryptBytes wraps plaintext inside an AES-256-GCM envelope (random DEK wrapped by HKDF-derived KEK,
// with JSON metadata bound as GCM Additional Authenticated Data).
func EncryptBytes(plaintext []byte, passphrase string, meta EnvelopeMeta) ([]byte, error) {
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	meta.PlaintextSize = int64(len(plaintext))
	sum := sha256.Sum256(plaintext)
	meta.SHA256Hex = fmt.Sprintf("%x", sum)
	meta.KeyID = ComputeKeyID(passphrase)

	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, fmt.Errorf("marshal envelope metadata: %w", err)
	}
	if len(metaBytes) > maxMetaBytes {
		return nil, errors.New("envelope metadata exceeds maximum size")
	}

	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("generate salt: %w", err)
	}
	kek, err := deriveKEK(passphrase, salt)
	if err != nil {
		return nil, err
	}
	dek := make([]byte, dekSize)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, fmt.Errorf("generate dek: %w", err)
	}

	kekBlock, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	kekGCM, err := cipher.NewGCM(kekBlock)
	if err != nil {
		return nil, err
	}
	wrapNonce := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, wrapNonce); err != nil {
		return nil, fmt.Errorf("generate wrap nonce: %w", err)
	}
	wrappedDEK := kekGCM.Seal(nil, wrapNonce, dek, metaBytes)

	dekBlock, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	dekGCM, err := cipher.NewGCM(dekBlock)
	if err != nil {
		return nil, err
	}
	payloadNonce := make([]byte, gcmNonceSize)
	if _, err := io.ReadFull(rand.Reader, payloadNonce); err != nil {
		return nil, fmt.Errorf("generate payload nonce: %w", err)
	}
	ciphertext := dekGCM.Seal(nil, payloadNonce, plaintext, metaBytes)

	// Wire layout:
	// [4: magic "MRBK"][1: version][16: salt][12: wrapNonce][48: wrappedDEK][12: payloadNonce][4: uint32 metaLen][metaBytes][ciphertext]
	headerLen := len(envelopeMagic) + 1 + saltSize + gcmNonceSize + wrappedDEKSize + gcmNonceSize + 4 + len(metaBytes)
	out := make([]byte, 0, headerLen+len(ciphertext))
	out = append(out, envelopeMagic...)
	out = append(out, envelopeVersion)
	out = append(out, salt...)
	out = append(out, wrapNonce...)
	out = append(out, wrappedDEK...)
	out = append(out, payloadNonce...)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(metaBytes))) //nolint:gosec // G115: len(metaBytes) bounded by maxMetaBytes (64 KiB)
	out = append(out, lenBuf[:]...)
	out = append(out, metaBytes...)
	out = append(out, ciphertext...)
	return out, nil
}

// DecryptBytes verifies and decrypts an AES-256-GCM backup envelope produced by EncryptBytes.
func DecryptBytes(envelope []byte, passphrase string) ([]byte, EnvelopeMeta, error) {
	minHeader := len(envelopeMagic) + 1 + saltSize + gcmNonceSize + wrappedDEKSize + gcmNonceSize + 4
	if len(envelope) < minHeader {
		return nil, EnvelopeMeta{}, errors.New("encrypted backup envelope is truncated")
	}
	if string(envelope[:4]) != envelopeMagic {
		return nil, EnvelopeMeta{}, errors.New("invalid encrypted backup magic header")
	}
	if envelope[4] != envelopeVersion {
		return nil, EnvelopeMeta{}, fmt.Errorf("unsupported encrypted backup version %d", envelope[4])
	}
	off := 5
	salt := envelope[off : off+saltSize]
	off += saltSize
	wrapNonce := envelope[off : off+gcmNonceSize]
	off += gcmNonceSize
	wrappedDEK := envelope[off : off+wrappedDEKSize]
	off += wrappedDEKSize
	payloadNonce := envelope[off : off+gcmNonceSize]
	off += gcmNonceSize
	metaLen := int(binary.BigEndian.Uint32(envelope[off : off+4]))
	off += 4
	if metaLen <= 0 || metaLen > maxMetaBytes || off+metaLen > len(envelope) {
		return nil, EnvelopeMeta{}, errors.New("corrupt encrypted backup metadata length")
	}
	metaBytes := envelope[off : off+metaLen]
	ciphertext := envelope[off+metaLen:]

	kek, err := deriveKEK(passphrase, salt)
	if err != nil {
		return nil, EnvelopeMeta{}, err
	}
	kekBlock, err := aes.NewCipher(kek)
	if err != nil {
		return nil, EnvelopeMeta{}, err
	}
	kekGCM, err := cipher.NewGCM(kekBlock)
	if err != nil {
		return nil, EnvelopeMeta{}, err
	}
	dek, err := kekGCM.Open(nil, wrapNonce, wrappedDEK, metaBytes)
	if err != nil {
		return nil, EnvelopeMeta{}, errors.New("failed to unwrap backup encryption key (invalid key or tampered envelope)")
	}

	dekBlock, err := aes.NewCipher(dek)
	if err != nil {
		return nil, EnvelopeMeta{}, err
	}
	dekGCM, err := cipher.NewGCM(dekBlock)
	if err != nil {
		return nil, EnvelopeMeta{}, err
	}
	plaintext, err := dekGCM.Open(nil, payloadNonce, ciphertext, metaBytes)
	if err != nil {
		return nil, EnvelopeMeta{}, errors.New("failed to decrypt backup payload (corrupted or tampered data)")
	}

	var meta EnvelopeMeta
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		return nil, EnvelopeMeta{}, fmt.Errorf("unmarshal envelope metadata: %w", err)
	}
	if meta.SHA256Hex != "" {
		sum := sha256.Sum256(plaintext)
		if fmt.Sprintf("%x", sum) != meta.SHA256Hex {
			return nil, EnvelopeMeta{}, errors.New("decrypted backup SHA-256 digest mismatch")
		}
	}
	return plaintext, meta, nil
}

// EncryptFile reads srcPath, encrypts it into an AES-256-GCM envelope, and writes dstPath atomically.
func EncryptFile(srcPath, dstPath, passphrase string, meta EnvelopeMeta) (int64, error) {
	raw, err := os.ReadFile(filepath.Clean(srcPath)) //nolint:gosec // G304: managed SQLite backup path
	if err != nil {
		return 0, fmt.Errorf("read plaintext backup: %w", err)
	}
	if meta.Filename == "" {
		meta.Filename = filepath.Base(srcPath)
	}
	enc, err := EncryptBytes(raw, passphrase, meta)
	if err != nil {
		return 0, err
	}
	if err := writeFileAtomic(dstPath, enc, 0o600); err != nil {
		return 0, err
	}
	return int64(len(enc)), nil
}

// DecryptFile reads an encrypted backup envelope from srcPath, decrypts & verifies it, and writes dstPath atomically.
func DecryptFile(srcPath, dstPath, passphrase string) (EnvelopeMeta, error) {
	raw, err := os.ReadFile(filepath.Clean(srcPath)) //nolint:gosec // G304: managed offsite backup path
	if err != nil {
		return EnvelopeMeta{}, fmt.Errorf("read encrypted backup: %w", err)
	}
	plain, meta, err := DecryptBytes(raw, passphrase)
	if err != nil {
		return EnvelopeMeta{}, err
	}
	if err := writeFileAtomic(dstPath, plain, 0o600); err != nil {
		return EnvelopeMeta{}, err
	}
	return meta, nil
}

func writeFileAtomic(dst string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mergerail-enc-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

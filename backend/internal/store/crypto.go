package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

// ErrDecryptFailed means decryption failed, usually a replaced key file or corrupted data
var ErrDecryptFailed = errors.New("decrypt failed: key mismatch or corrupted data")

// ErrUnknownKeyID means the value names a key the ring does not hold. That is
// a key file to repair - put the key back - not a value to guess at, so it is
// its own error rather than a generic decrypt failure.
var ErrUnknownKeyID = errors.New("the value names a key that is not in the key file")

// KeySize is the key length required by AES-256
const KeySize = 32

// cipherVersionPrefix marks a value encrypted under a named key:
// v1.<keyid>.<base64 nonce+ciphertext>.
const cipherVersionPrefix = "v1."

// Encryptor protects sensitive fields (Tencent Cloud SecretKey, ntfy passwords, ...) with AES-256-GCM
type Encryptor struct {
	ring *KeyRing
	gcm  map[string]cipher.AEAD
}

// NewEncryptor builds an encryptor from a 32 byte key. The key's id is derived
// from the key itself, so a value it writes stays decryptable whenever the
// same key is loaded again, from the file or from DDNS_CRYPTO_KEY.
func NewEncryptor(key []byte) (*Encryptor, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("key must be %d bytes, got %d", KeySize, len(key))
	}
	return newEncryptor(SingleKeyRing(key))
}

// NewEncryptorFromRing builds an encryptor over a key ring: new values go
// under the current key, and stored values are read with the key they name.
func NewEncryptorFromRing(ring *KeyRing) (*Encryptor, error) {
	if ring == nil {
		return nil, errors.New("the key ring is nil")
	}
	return newEncryptor(ring)
}

func newEncryptor(ring *KeyRing) (*Encryptor, error) {
	gcm := make(map[string]cipher.AEAD, len(ring.keys))
	for id, key := range ring.keys {
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("create AES cipher for key %s: %w", id, err)
		}
		one, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("create GCM for key %s: %w", id, err)
		}
		gcm[id] = one
	}
	return &Encryptor{ring: ring, gcm: gcm}, nil
}

// CurrentID names the key new values are encrypted under.
func (e *Encryptor) CurrentID() string { return e.ring.CurrentID() }

// KeyRing exposes the ring this encryptor reads and writes with.
func (e *Encryptor) KeyRing() *KeyRing { return e.ring }

// Encrypt encrypts plaintext and returns the value as stored: the current
// key's id, then base64 of nonce+ciphertext under it.
//
// The id travels with the value. That is what makes the key changeable: a
// value never says what key it needs, it says who wrote it, and the ring
// decides whether that key is still here.
func (e *Encryptor) Encrypt(plain string) (string, error) {
	id := e.ring.CurrentID()
	gcm := e.gcm[id]
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	// The nonce is prefixed to the ciphertext and stored along with it
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return cipherVersionPrefix + id + "." + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt decrypts a value produced by Encrypt, in either of the two forms a
// stored value can take:
//
//   - v1.<id>.<base64>: the id names the key. A key the ring does not hold is
//     ErrUnknownKeyID, because that is a key file to repair, not a value to
//     guess;
//   - <base64>: the pre-versioning form, which names no key, so every key of
//     the ring is tried, the current one first. An auth failure is how a
//     value says it was not written under a key.
func (e *Encryptor) Decrypt(encoded string) (string, error) {
	if id, payload, ok := parseCipherPrefix(encoded); ok {
		if e.ring.Get(id) == nil {
			return "", fmt.Errorf("%w: %s", ErrUnknownKeyID, id)
		}
		plain, err := e.open(id, payload)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrDecryptFailed, err)
		}
		return plain, nil
	}
	for _, id := range e.ring.All() {
		if plain, err := e.open(id, encoded); err == nil {
			return plain, nil
		}
	}
	return "", fmt.Errorf("%w: no key of the ring decrypts this value", ErrDecryptFailed)
}

// open decrypts a base64 nonce+ciphertext with the one key.
func (e *Encryptor) open(id, encoded string) (string, error) {
	gcm := e.gcm[id]
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("base64 decode failed")
	}
	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize+1 {
		return "", fmt.Errorf("data too short")
	}
	nonce, ciphertext := data[:nonceSize], data[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("verification failed")
	}
	return string(plain), nil
}

// parseCipherPrefix splits a stored value into the key id and the base64
// payload it was written under. A value of the old form has no prefix: the
// prefix is "v1.", eight lowercase hex characters and a further dot, and no
// base64 payload can ever spell that, since base64 carries no dot at all.
func parseCipherPrefix(encoded string) (id, payload string, ok bool) {
	rest, found := strings.CutPrefix(encoded, cipherVersionPrefix)
	if !found {
		return "", "", false
	}
	id, payload, found = strings.Cut(rest, ".")
	if !found || len(id) != 8 {
		return "", "", false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", "", false
		}
	}
	return id, payload, true
}

// GenerateKey generates a new random key
func GenerateKey() ([]byte, error) {
	key := make([]byte, KeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate random key: %w", err)
	}
	return key, nil
}

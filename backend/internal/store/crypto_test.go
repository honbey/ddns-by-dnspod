package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key, err := GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	enc, err := NewEncryptor(key)
	if err != nil {
		t.Fatalf("NewEncryptor: %v", err)
	}

	plain := "AKIDExampleSecretKey-123456"
	encoded, err := enc.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if encoded == plain {
		t.Fatal("ciphertext must differ from plaintext")
	}
	// The value names the key it was written under.
	wantPrefix := "v1." + KeyID(key) + "."
	if !strings.HasPrefix(encoded, wantPrefix) {
		t.Fatalf("ciphertext %q does not carry the prefix %q", encoded, wantPrefix)
	}

	got, err := enc.Decrypt(encoded)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if got != plain {
		t.Fatalf("round trip mismatch: %q != %q", got, plain)
	}
}

// TestDecryptUnknownKeyID separates "the key file lost a key" from "the data
// is corrupt": a value that names a key the ring does not hold fails with its
// own error, because that is a file to repair, not a guess to make.
func TestDecryptUnknownKeyID(t *testing.T) {
	keyA, _ := GenerateKey()
	keyB, _ := GenerateKey()
	encA, _ := NewEncryptor(keyA)
	encB, _ := NewEncryptor(keyB)

	encoded, err := encA.Encrypt("secret")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := encB.Decrypt(encoded); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("Decrypt with a ring missing the key = %v, want ErrUnknownKeyID", err)
	}
}

// TestDecryptLegacyValueWithoutPrefix reads a value in the pre-versioning
// form, which names no key, under a ring that holds more than one key: the
// value is found by trying the keys, the current one first.
func TestDecryptLegacyValueWithoutPrefix(t *testing.T) {
	keyOld, _ := GenerateKey()
	keyNew, _ := GenerateKey()

	// Write the value the old way: bare base64 of nonce+ciphertext.
	block, err := aes.NewCipher(keyOld)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatalf("nonce: %v", err)
	}
	legacy := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte("old secret"), nil))

	// A ring holding both keys, the new one current: the value was written
	// under the one that is no longer current.
	ring, err := NewKeyRing(map[string][]byte{
		KeyID(keyOld): keyOld,
		KeyID(keyNew): keyNew,
	}, KeyID(keyNew))
	if err != nil {
		t.Fatalf("ring: %v", err)
	}
	enc, err := NewEncryptorFromRing(ring)
	if err != nil {
		t.Fatalf("encryptor: %v", err)
	}
	if got, err := enc.Decrypt(legacy); err != nil || got != "old secret" {
		t.Fatalf("Decrypt(legacy) = %q, %v; want the old secret", got, err)
	}

	// A ring that lost the old key reports the mismatch, not a guess.
	ringOnlyNew := SingleKeyRing(keyNew)
	encOnlyNew, _ := NewEncryptorFromRing(ringOnlyNew)
	if _, err := encOnlyNew.Decrypt(legacy); !errors.Is(err, ErrDecryptFailed) {
		t.Fatalf("Decrypt with the wrong single key = %v, want ErrDecryptFailed", err)
	}
}

// TestEncryptUsesTheCurrentKey is the half of rotation that the format makes
// safe: after the current key changes, new values go under the new id while
// the old values still read.
func TestEncryptUsesTheCurrentKey(t *testing.T) {
	keyOld, _ := GenerateKey()
	keyNew, _ := GenerateKey()
	ring, err := NewKeyRing(map[string][]byte{
		KeyID(keyOld): keyOld,
		KeyID(keyNew): keyNew,
	}, KeyID(keyNew))
	if err != nil {
		t.Fatalf("ring: %v", err)
	}
	enc, err := NewEncryptorFromRing(ring)
	if err != nil {
		t.Fatalf("encryptor: %v", err)
	}

	newValue, err := enc.Encrypt("written after rotation")
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if !strings.HasPrefix(newValue, "v1."+KeyID(keyNew)+".") {
		t.Fatalf("new value %q is not under the current key", newValue)
	}
	if got, err := enc.Decrypt(newValue); err != nil || got != "written after rotation" {
		t.Fatalf("Decrypt = %q, %v", got, err)
	}
}

func TestNewEncryptorRejectsWrongKeySize(t *testing.T) {
	if _, err := NewEncryptor(make([]byte, KeySize-1)); err == nil {
		t.Fatal("short key must be rejected")
	}
	if _, err := NewEncryptor(make([]byte, KeySize+1)); err == nil {
		t.Fatal("long key must be rejected")
	}
}

func TestDecryptRejectsGarbage(t *testing.T) {
	key, _ := GenerateKey()
	enc, _ := NewEncryptor(key)

	if _, err := enc.Decrypt(strings.Repeat("A", 64)); err == nil {
		t.Fatal("garbage input must fail to decrypt")
	}
	if _, err := enc.Decrypt("not-base64!!!"); err == nil {
		t.Fatal("non base64 input must fail to decrypt")
	}
	// A prefix that names no key of the ring is the unknown-key error.
	if _, err := enc.Decrypt("v1.deadbeef." + strings.Repeat("A", 32)); !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("unknown key id = %v, want ErrUnknownKeyID", err)
	}
}

// TestParseCipherPrefix pins the boundary between the two stored forms: a
// value of the old form must never be mistaken for one that names a key.
func TestParseCipherPrefix(t *testing.T) {
	if _, _, ok := parseCipherPrefix("Ymxh"); ok {
		t.Fatal("a bare base64 value was taken for a prefixed one")
	}
	// Base64 carries no dot, so a payload cannot spell the prefix by chance;
	// the shapes that are close to it must still be refused.
	closeCalls := []string{
		"v1.",                    // no id
		"v1.deadbee.",            // no payload
		"v1.deadbe.f.abc",        // id too short
		"v1.deadbeeff.abc",       // id too long
		"v1.DEADBEEF.abc",        // uppercase is not this alphabet
		"v1.deadbeeg.abc",        // g is not a hex character
		"v2.deadbeef.abc",        // another version
	}
	for _, call := range closeCalls {
		if _, _, ok := parseCipherPrefix(call); ok {
			t.Errorf("parseCipherPrefix(%q) accepted a malformed prefix", call)
		}
	}
	if id, payload, ok := parseCipherPrefix("v1.deadbeef.YWJj"); !ok || id != "deadbeef" || payload != "YWJj" {
		t.Fatalf("parseCipherPrefix = %q, %q, %v; want deadbeef, YWJj, true", id, payload, ok)
	}
}

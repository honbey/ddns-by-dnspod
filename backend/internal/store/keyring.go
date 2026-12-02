package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// keyFileFormatV1 is the format tag of the key file that holds several keys.
const keyFileFormatV1 = "v1"

// KeyID derives the identifier of a key from its material: the first eight
// hex characters of the key's SHA-256.
//
// Derivation rather than assignment is what lets the same key keep the same
// id wherever it comes from - the key file, the DDNS_CRYPTO_KEY variable, a
// backup restored elsewhere - so a value encrypted under it stays decryptable
// when the source of the key changes.
func KeyID(key []byte) string {
	sum := sha256.Sum256(key)
	return hex.EncodeToString(sum[:])[:8]
}

// KeyRing holds the keys this deployment can decrypt with and names the one
// new values are encrypted with.
type KeyRing struct {
	current string
	keys    map[string][]byte
}

// NewKeyRing validates the material: every key is the right length and its id
// matches it, and the current key is one of them. A file whose ids do not
// match its keys is refused at read time, where a person can still fix it,
// rather than at the first decryption, where it would look like corruption.
func NewKeyRing(keys map[string][]byte, current string) (*KeyRing, error) {
	if len(keys) == 0 {
		return nil, errors.New("the key ring holds no key")
	}
	for id, key := range keys {
		if len(key) != KeySize {
			return nil, fmt.Errorf("key %s is %d bytes, want %d", id, len(key), KeySize)
		}
		if KeyID(key) != id {
			return nil, fmt.Errorf("key %s does not match its material, which identifies as %s", id, KeyID(key))
		}
	}
	if _, ok := keys[current]; !ok {
		return nil, fmt.Errorf("the current key %s is not in the ring", current)
	}
	return &KeyRing{current: current, keys: keys}, nil
}

// SingleKeyRing wraps one key, as the DDNS_CRYPTO_KEY variable and a fresh
// deployment do.
func SingleKeyRing(key []byte) *KeyRing {
	id := KeyID(key)
	return &KeyRing{current: id, keys: map[string][]byte{id: key}}
}

// CurrentID names the key new values are encrypted with.
func (r *KeyRing) CurrentID() string { return r.current }

// Get returns the key with the id, or nil when the ring does not hold it.
func (r *KeyRing) Get(id string) []byte { return r.keys[id] }

// All lists the ids, the current key first and the rest in sorted order, so a
// value that names no key is tried under the one most likely to have written
// it.
func (r *KeyRing) All() []string {
	others := make([]string, 0, len(r.keys)-1)
	for id := range r.keys {
		if id != r.current {
			others = append(others, id)
		}
	}
	sort.Strings(others)
	return append([]string{r.current}, others...)
}

// keyFile is the v1 form of the key file: every key the deployment can
// decrypt with, and the one that is current.
type keyFile struct {
	Format  string            `json:"format"`
	Current string            `json:"current"`
	Keys    map[string]string `json:"keys"`
}

// loadOrCreateKeyRing loads the key material: the DDNS_CRYPTO_KEY variable
// first, then the key file, else a fresh key written in the v1 form.
//
// The variable keeps its single-key meaning: it names the whole ring, and the
// file is not read at all while it is set. The file is read in its v1 form
// (JSON, several keys) or the v0 form (a single base64 line), and a v0 file
// is rewritten to v1 in place: the extra room is what lets a rotation keep
// the old key next to the new one.
func loadOrCreateKeyRing(keyFile string) (*KeyRing, error) {
	if env := os.Getenv("DDNS_CRYPTO_KEY"); env != "" {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(env))
		if err != nil {
			return nil, fmt.Errorf("DDNS_CRYPTO_KEY must be base64 encoded: %w", err)
		}
		if len(key) != KeySize {
			return nil, fmt.Errorf("DDNS_CRYPTO_KEY must decode to %d bytes, got %d", KeySize, len(key))
		}
		return SingleKeyRing(key), nil
	}

	if keyFile == "" {
		keyFile = "data/secret.key"
	}

	if raw, err := os.ReadFile(keyFile); err == nil {
		return loadKeyRingFromFile(keyFile, raw)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read key file: %w", err)
	}

	// First run: generate a new key
	key, err := GenerateKey()
	if err != nil {
		return nil, err
	}
	ring := SingleKeyRing(key)
	if err := writeKeyRing(keyFile, ring); err != nil {
		return nil, err
	}
	return ring, nil
}

// loadKeyRingFromFile reads the file in either format, tightening its
// permissions the way a file copied or mounted into place may have escaped
// them. A file a new key would never be created with cannot be trusted to
// stay that way on a shared disk.
func loadKeyRingFromFile(path string, raw []byte) (*KeyRing, error) {
	if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
		if chmodErr := os.Chmod(path, 0o600); chmodErr != nil {
			slog.Warn("could not restrict the permissions of the key file", "path", path, "error", chmodErr)
		}
	}

	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, "{") {
		var file keyFile
		if err := json.Unmarshal([]byte(text), &file); err != nil {
			return nil, fmt.Errorf("key file %s is not valid %s JSON: %w", path, keyFileFormatV1, err)
		}
		if file.Format != keyFileFormatV1 {
			return nil, fmt.Errorf("key file %s has the unknown format %q", path, file.Format)
		}
		keys := make(map[string][]byte, len(file.Keys))
		for id, encoded := range file.Keys {
			key, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return nil, fmt.Errorf("key file %s: key %s is not valid base64: %w", path, id, err)
			}
			keys[id] = key
		}
		ring, err := NewKeyRing(keys, file.Current)
		if err != nil {
			return nil, fmt.Errorf("key file %s: %w", path, err)
		}
		return ring, nil
	}

	// v0: a single base64 line, the whole key file being one key.
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, fmt.Errorf("key file %s is not valid base64: %w", path, err)
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("key file %s should hold %d bytes, got %d", path, KeySize, len(key))
	}
	ring := SingleKeyRing(key)
	if err := writeKeyRing(path, ring); err != nil {
		// The ring is in memory and works; the file stays v0 and the upgrade
		// is tried again at the next start.
		slog.Warn("could not upgrade the key file to the multi-key format", "path", path, "error", err)
	}
	return ring, nil
}

// writeKeyRing writes the ring in the v1 form. The write goes through a
// temporary file that is renamed into place, so a run that dies halfway leaves
// the previous key file intact instead of a file that is neither v0 nor v1.
func writeKeyRing(path string, ring *KeyRing) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create key directory: %w", err)
		}
	}
	file := keyFile{
		Format:  keyFileFormatV1,
		Current: ring.current,
		Keys:    make(map[string]string, len(ring.keys)),
	}
	for id, key := range ring.keys {
		file.Keys[id] = base64.StdEncoding.EncodeToString(key)
	}
	data, err := json.MarshalIndent(&file, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the key file: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".secret.key.*")
	if err != nil {
		return fmt.Errorf("write key file: %w", err)
	}
	tmpName := tmp.Name()
	failed := true
	defer func() {
		if failed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write key file: %w", err)
	}
	// Flush before the rename, so a crash cannot leave the name pointing at
	// data the disk never received. CreateTemp makes the file 0600 already.
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("flush the key file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write key file: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("put the key file in place: %w", err)
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		// The rename already happened; the key file is there.
		slog.Warn("could not flush the key file directory", "error", err)
	}
	failed = false
	return nil
}

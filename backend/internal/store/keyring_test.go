package store

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"testing"
)

// TestKeyIDIsStablePerKey is the property the rotation design stands on: the
// same key material identifies as the same key wherever it is loaded from, so
// a value it encrypted stays decryptable when the source of the key changes.
func TestKeyIDIsStablePerKey(t *testing.T) {
	key, _ := GenerateKey()
	other, _ := GenerateKey()

	id1 := KeyID(key)
	id2 := KeyID(append([]byte(nil), key...))
	if id1 != id2 {
		t.Fatalf("the same key identified differently: %s != %s", id1, id2)
	}
	if id1 == KeyID(other) {
		t.Fatal("two different keys share an id")
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(id1) {
		t.Fatalf("key id %q is not eight lowercase hex characters", id1)
	}
}

func TestNewKeyRingValidates(t *testing.T) {
	key, _ := GenerateKey()
	other, _ := GenerateKey()
	id, otherID := KeyID(key), KeyID(other)

	if _, err := NewKeyRing(nil, id); err == nil {
		t.Fatal("an empty ring was accepted")
	}
	if _, err := NewKeyRing(map[string][]byte{id: key[:10]}, id); err == nil {
		t.Fatal("a short key was accepted")
	}
	// An id that does not match its material is a hand-edited file: refuse it
	// at read time, where a person can still fix it.
	if _, err := NewKeyRing(map[string][]byte{otherID: key}, otherID); err == nil {
		t.Fatal("an id that does not match its key was accepted")
	}
	if _, err := NewKeyRing(map[string][]byte{id: key}, otherID); err == nil {
		t.Fatal("a current key outside the ring was accepted")
	}
	if ring, err := NewKeyRing(map[string][]byte{id: key, otherID: other}, otherID); err != nil {
		t.Fatalf("a valid ring was rejected: %v", err)
	} else if got := ring.All(); len(got) != 2 || got[0] != otherID {
		t.Fatalf("All() = %v, want the current key first", got)
	}
}

// TestKeyRingAllOrdersPutsTheCurrentKeyFirst so a value that names no key is
// tried under the key most likely to have written it.
func TestKeyRingAllOrders(t *testing.T) {
	keys := make(map[string][]byte)
	current := ""
	for i := 0; i < 3; i++ {
		key, _ := GenerateKey()
		id := KeyID(key)
		keys[id] = key
		if i == 2 {
			current = id
		}
	}
	ring, err := NewKeyRing(keys, current)
	if err != nil {
		t.Fatalf("ring: %v", err)
	}
	all := ring.All()
	if len(all) != 3 || all[0] != current {
		t.Fatalf("All() = %v, want %s first", all, current)
	}
	rest := append([]string(nil), all[1:]...)
	sort.Strings(rest)
	if rest[0] > rest[1] {
		t.Fatalf("the non-current keys are not sorted: %v", all)
	}
}

func keyFileFixture(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret.key")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write the key file: %v", err)
	}
	return path
}

// TestKeyFileLegacyUpgrade is the in-place move from a single base64 line to
// the multi-key JSON: the key keeps its id, the file ends up readable in the
// new form, and a second read changes nothing.
func TestKeyFileLegacyUpgrade(t *testing.T) {
	key, _ := GenerateKey()
	path := keyFileFixture(t, base64.StdEncoding.EncodeToString(key)+"\n")

	ring, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("load the legacy file: %v", err)
	}
	if ring.CurrentID() != KeyID(key) || ring.Get(KeyID(key)) == nil {
		t.Fatalf("the ring lost the key it read: current=%s", ring.CurrentID())
	}

	// The file is now in the v1 form.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the upgraded file: %v", err)
	}
	var file keyFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("the upgraded file is not JSON: %v", err)
	}
	if file.Format != keyFileFormatV1 || file.Current != KeyID(key) {
		t.Fatalf("upgraded file = %+v, want format %s and current %s", file, keyFileFormatV1, KeyID(key))
	}
	if _, err := loadOrCreateKeyRing(path); err != nil {
		t.Fatalf("the second load of the upgraded file failed: %v", err)
	}
}

// TestKeyFileMultiKeyReadsBack is the rotation side of the file: several keys,
// one current, and the current one honored on read.
func TestKeyFileMultiKeyReadsBack(t *testing.T) {
	keyOld, _ := GenerateKey()
	keyNew, _ := GenerateKey()
	file := keyFile{
		Format:  keyFileFormatV1,
		Current: KeyID(keyNew),
		Keys: map[string]string{
			KeyID(keyOld): base64.StdEncoding.EncodeToString(keyOld),
			KeyID(keyNew): base64.StdEncoding.EncodeToString(keyNew),
		},
	}
	raw, _ := json.Marshal(&file)
	path := keyFileFixture(t, string(raw))

	ring, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("load the multi-key file: %v", err)
	}
	if ring.CurrentID() != KeyID(keyNew) {
		t.Fatalf("current = %s, want the file's current key", ring.CurrentID())
	}
	if ring.Get(KeyID(keyOld)) == nil {
		t.Fatal("the non-current key was dropped")
	}
}

func TestKeyFileRefusesBroken(t *testing.T) {
	if _, err := loadOrCreateKeyRing(keyFileFixture(t, "not-base64!!!")); err == nil {
		t.Fatal("a file that is neither v0 nor v1 was accepted")
	}
	// A JSON file that is not this format.
	if _, err := loadOrCreateKeyRing(keyFileFixture(t, `{"format":"v9","current":"x","keys":{}}`)); err == nil {
		t.Fatal("an unknown format was accepted")
	}
	// A v1 file whose current key is not one of its keys.
	if _, err := loadOrCreateKeyRing(keyFileFixture(t, `{"format":"v1","current":"deadbeef","keys":{}}`)); err == nil {
		t.Fatal("a v1 file without its current key was accepted")
	}
}

// TestKeyFilePermissionsAreTightened covers a file that arrived looser than a
// key would be created: it is narrowed on read, so a mounted backup cannot
// keep the key world-readable.
func TestKeyFilePermissionsAreTightened(t *testing.T) {
	key, _ := GenerateKey()
	path := keyFileFixture(t, base64.StdEncoding.EncodeToString(key)+"\n")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("loosen the file: %v", err)
	}
	if _, err := loadOrCreateKeyRing(path); err != nil {
		t.Fatalf("load: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions after load = %o, want 600", perm)
	}
}

// TestKeyFileCreatedOnFirstRun is the fresh deployment: no file becomes one,
// in the v1 form, with permissions a new key would be created with.
func TestKeyFileCreatedOnFirstRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "secret.key")
	ring, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	if ring.CurrentID() == "" || ring.Get(ring.CurrentID()) == nil {
		t.Fatal("the fresh ring holds no key")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the key file was not created: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("created file permissions = %o, want 600", perm)
	}
	var file keyFile
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("the created file is not v1 JSON: %v", err)
	}
}

// TestKeyFileEnvShadowsTheFile keeps the documented meaning of the variable:
// while it is set it is the whole ring, and the file is not read at all.
func TestKeyFileEnvShadowsTheFile(t *testing.T) {
	envKey, _ := GenerateKey()
	fileKey, _ := GenerateKey()
	t.Setenv("DDNS_CRYPTO_KEY", base64.StdEncoding.EncodeToString(envKey))

	path := keyFileFixture(t, base64.StdEncoding.EncodeToString(fileKey)+"\n")
	ring, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if ring.CurrentID() != KeyID(envKey) {
		t.Fatalf("current = %s, want the env var's key", ring.CurrentID())
	}
	if ring.Get(KeyID(fileKey)) != nil {
		t.Fatal("the file was read while DDNS_CRYPTO_KEY is set")
	}
}

// TestRotateKeyFileAddsAndSwitches is the first step of a rotation: the new
// key is current, the old one stays, and a value the old key wrote still
// decrypts through the ring.
func TestRotateKeyFileAddsAndSwitches(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.key")
	if _, err := loadOrCreateKeyRing(path); err != nil {
		t.Fatalf("seed the key file: %v", err)
	}
	before, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("read the seed ring: %v", err)
	}
	encBefore, _ := NewEncryptorFromRing(before)
	value, err := encBefore.Encrypt("written before rotation")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	newID, err := RotateKeyFile(path)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if newID == before.CurrentID() {
		t.Fatal("rotation kept the old key current")
	}
	after, err := loadOrCreateKeyRing(path)
	if err != nil {
		t.Fatalf("read the rotated ring: %v", err)
	}
	if after.CurrentID() != newID {
		t.Fatalf("current after rotation = %s, want %s", after.CurrentID(), newID)
	}
	if after.Get(before.CurrentID()) == nil {
		t.Fatal("rotation dropped the old key")
	}
	encAfter, _ := NewEncryptorFromRing(after)
	if got, err := encAfter.Decrypt(value); err != nil || got != "written before rotation" {
		t.Fatalf("the old value no longer decrypts: %q, %v", got, err)
	}
	// New values go under the new key.
	fresh, err := encAfter.Encrypt("written after rotation")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if id, _, ok := parseCipherPrefix(fresh); !ok || id != newID {
		t.Fatalf("new value is under %q, want %q", id, newID)
	}
}

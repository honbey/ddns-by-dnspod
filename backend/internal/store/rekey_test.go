package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"ddns-by-dnspod/internal/config"
	"ddns-by-dnspod/internal/model"
)

// legacyEncrypt writes a value in the pre-versioning form: bare base64 of
// nonce+ciphertext, no key named. It is how the tests build the state a
// deployment upgraded from an older build is in.
func legacyEncrypt(t *testing.T, key []byte, plain string) string {
	t.Helper()
	block, err := aes.NewCipher(key)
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
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil))
}

// rekeyStore opens a store on a fresh database in a temp directory and
// returns the config, so the store can be reopened against the same files.
func rekeyStore(t *testing.T) (*Store, *config.Config) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{
		Database: config.DatabaseConfig{Path: filepath.Join(dir, "rekey.db")},
		Crypto:   config.CryptoConfig{KeyFile: filepath.Join(dir, "secret.key")},
	}
	st, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, cfg
}

// seedLegacySecrets puts all three stored secrets in the pre-versioning form
// under the current key: the state an upgrade finds.
func seedLegacySecrets(t *testing.T, st *Store) {
	t.Helper()
	enc := st.Encryptor()
	key := enc.KeyRing().Get(enc.CurrentID())

	account := model.Account{Name: "acc", SecretID: "id", SecretKey: legacyEncrypt(t, key, "AKIDexample")}
	if err := st.DB().Create(&account).Error; err != nil {
		t.Fatalf("create the account: %v", err)
	}
	channel := model.NotifyChannel{
		Name:    "ntfy",
		Type:    model.ChannelNtfy,
		Enabled: true,
		Config:  fmt.Sprintf(`{"server":"https://ntfy.example","topic":"t","password":"%s"}`, legacyEncrypt(t, key, "chan-pw")),
	}
	if err := st.DB().Create(&channel).Error; err != nil {
		t.Fatalf("create the channel: %v", err)
	}
	plain, _ := json.Marshal(map[string]rekeyAcmeEntry{
		"https://ca.example/dir": {Key: legacyEncrypt(t, key, "account-key"), KeyHint: "abc", AccountURL: "https://ca.example/acct/1"},
	})
	if err := st.SaveSetting(t.Context(), AcmeAccountSettingKey, string(plain)); err != nil {
		t.Fatalf("save the ACME accounts: %v", err)
	}
}

// TestRekeyFullRotation is the documented rotation, end to end: rotate, rekey,
// drop the old key, and everything still reads.
func TestRekeyFullRotation(t *testing.T) {
	st, cfg := rekeyStore(t)
	oldID := st.Encryptor().CurrentID()
	seedLegacySecrets(t, st)
	if err := st.Close(); err != nil {
		t.Fatalf("close before rotation: %v", err)
	}

	newID, err := RotateKeyFile(cfg.Crypto.KeyFile)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if newID == oldID {
		t.Fatal("rotation kept the old key current")
	}

	// Reopen so the store reads the ring the rotation left on disk: the old
	// key and the new one, the new one current.
	st, err = New(cfg)
	if err != nil {
		t.Fatalf("reopen after rotation: %v", err)
	}
	if st.Encryptor().CurrentID() != newID {
		t.Fatalf("the reopened store is not on the rotated key: %s", st.Encryptor().CurrentID())
	}

	rewritten, err := Rekey(st)
	if err != nil {
		t.Fatalf("rekey: %v", err)
	}
	if rewritten != 3 {
		t.Fatalf("rekey rewrote %d values, want the three stored secrets", rewritten)
	}

	wantPrefix := "v1." + newID + "."
	var account model.Account
	if err := st.DB().First(&account, 1).Error; err != nil {
		t.Fatalf("read the account: %v", err)
	}
	if !strings.HasPrefix(account.SecretKey, wantPrefix) {
		t.Fatalf("the account secret is not under the new key: %q", account.SecretKey)
	}
	var channel model.NotifyChannel
	if err := st.DB().First(&channel, 1).Error; err != nil {
		t.Fatalf("read the channel: %v", err)
	}
	var channelConfig map[string]any
	if err := json.Unmarshal([]byte(channel.Config), &channelConfig); err != nil {
		t.Fatalf("read the channel config: %v", err)
	}
	if password, _ := channelConfig["password"].(string); !strings.HasPrefix(password, wantPrefix) {
		t.Fatalf("the channel password is not under the new key: %q", password)
	}
	raw, _, err := st.Setting(t.Context(), AcmeAccountSettingKey)
	if err != nil {
		t.Fatalf("read the ACME setting: %v", err)
	}
	accounts := make(map[string]rekeyAcmeEntry)
	if err := json.Unmarshal([]byte(raw), &accounts); err != nil {
		t.Fatalf("read the ACME accounts: %v", err)
	}
	if !strings.HasPrefix(accounts["https://ca.example/dir"].Key, wantPrefix) {
		t.Fatalf("the ACME key is not under the new key: %q", accounts["https://ca.example/dir"].Key)
	}

	// A second run changes nothing: every value is already under the current
	// key, and the verification above is what keeps it honest.
	again, err := Rekey(st)
	if err != nil {
		t.Fatalf("the second rekey: %v", err)
	}
	if again != 0 {
		t.Fatalf("the second rekey rewrote %d values, want 0", again)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Nothing is encrypted under the old key any more, so it is free to be
	// removed from the file - and every value must still read without it.
	ring, err := loadOrCreateKeyRing(cfg.Crypto.KeyFile)
	if err != nil {
		t.Fatalf("read the rotated ring: %v", err)
	}
	delete(ring.keys, oldID)
	if err := writeKeyRing(cfg.Crypto.KeyFile, ring); err != nil {
		t.Fatalf("drop the old key: %v", err)
	}
	st, err = New(cfg)
	if err != nil {
		t.Fatalf("reopen without the old key: %v", err)
	}
	final, err := Rekey(st)
	if err != nil {
		t.Fatalf("a value still needs the dropped key: %v", err)
	}
	if final != 0 {
		t.Fatalf("rekey without the old key rewrote %d values, want 0", final)
	}
}

// TestRekeyRefusesAnUndecryptableValue is the failure a rekey must not hide:
// a value no key of the ring can read is reported, and the run stops rather
// than moving on and leaving it behind.
func TestRekeyRefusesAnUndecryptableValue(t *testing.T) {
	st, _ := rekeyStore(t)
	// A value in the v1 form that names a key this ring never had.
	brokenValue := "v1." + "deadbeef" + "." + base64.StdEncoding.EncodeToString([]byte("x"))
	broken := model.Account{Name: "broken", SecretID: "id", SecretKey: brokenValue}
	if err := st.DB().Create(&broken).Error; err != nil {
		t.Fatalf("create the broken account: %v", err)
	}
	seedLegacySecrets(t, st)

	rewritten, err := Rekey(st)
	if !errors.Is(err, ErrUnknownKeyID) {
		t.Fatalf("rekey = %d, %v; want the unknown key to be reported", rewritten, err)
	}
	if rewritten != 0 {
		t.Fatalf("the run wrote %d values before failing", rewritten)
	}
	// The run stopped at the first unreadable value and changed nothing: the
	// broken value is stored exactly as it was seeded, unreadable as before.
	var account model.Account
	if err := st.DB().First(&account, 1).Error; err != nil {
		t.Fatalf("read the account: %v", err)
	}
	if account.SecretKey != brokenValue {
		t.Fatalf("the broken value was touched: %q", account.SecretKey)
	}
}

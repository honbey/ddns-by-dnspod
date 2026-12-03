package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"ddns-by-dnspod/internal/model"
)

// Rekey re-encrypts every stored secret with the current key and reports how
// many values it rewrote.
//
// The three places a secret is stored, and the only three:
//
//   - accounts.secret_key, one per DNSPod account;
//   - the ntfy password in a channel's config JSON, when it has one;
//   - each account key in the acme.account setting, one per directory.
//
// A value already under the current key is verified and left alone, so a
// second run changes nothing. A value the ring cannot decrypt is an error,
// not a skip: a rekey that silently left a value behind would report success
// on a database whose secret is already lost.
func Rekey(st *Store) (int, error) {
	enc := st.Encryptor()
	updated := 0

	var accounts []model.Account
	if err := st.DB().Order("id").Find(&accounts).Error; err != nil {
		return updated, fmt.Errorf("read the accounts: %w", err)
	}
	for i := range accounts {
		if accounts[i].SecretKey == "" {
			continue
		}
		newValue, changed, err := reencrypt(enc, accounts[i].SecretKey)
		if err != nil {
			return updated, fmt.Errorf("the secret of account %q: %w", accounts[i].Name, err)
		}
		if changed {
			if err := st.DB().Model(&model.Account{}).Where("id = ?", accounts[i].ID).
				Update("secret_key", newValue).Error; err != nil {
				return updated, fmt.Errorf("write the secret of account %q: %w", accounts[i].Name, err)
			}
			updated++
		}
	}

	var channels []model.NotifyChannel
	if err := st.DB().Order("id").Find(&channels).Error; err != nil {
		return updated, fmt.Errorf("read the notification channels: %w", err)
	}
	for i := range channels {
		// The password is the only secret a channel config holds, and only
		// the ntfy type has one.
		if channels[i].Type != model.ChannelNtfy || channels[i].Config == "" {
			continue
		}
		newConfig, changed, err := reencryptChannelConfig(enc, channels[i].Config)
		if err != nil {
			return updated, fmt.Errorf("the config of channel %q: %w", channels[i].Name, err)
		}
		if changed {
			if err := st.DB().Model(&model.NotifyChannel{}).Where("id = ?", channels[i].ID).
				Update("config", newConfig).Error; err != nil {
				return updated, fmt.Errorf("write the config of channel %q: %w", channels[i].Name, err)
			}
			updated++
		}
	}

	raw, found, err := st.Setting(context.Background(), AcmeAccountSettingKey)
	if err != nil {
		return updated, err
	}
	if found {
		newRaw, changed, err := reencryptAcmeAccounts(enc, raw)
		if err != nil {
			return updated, err
		}
		if changed {
			if err := st.SaveSetting(context.Background(), AcmeAccountSettingKey, newRaw); err != nil {
				return updated, err
			}
			updated++
		}
	}

	return updated, nil
}

// reencrypt decrypts one stored value and re-encrypts it under the current
// key, reporting whether the stored form changed.
func reencrypt(enc *Encryptor, encoded string) (string, bool, error) {
	if id, _, ok := parseCipherPrefix(encoded); ok && id == enc.CurrentID() {
		if _, err := enc.Decrypt(encoded); err != nil {
			return "", false, fmt.Errorf("the value on the current key does not decrypt: %w", err)
		}
		return encoded, false, nil
	}
	plain, err := enc.Decrypt(encoded)
	if err != nil {
		return "", false, err
	}
	fresh, err := enc.Encrypt(plain)
	if err != nil {
		return "", false, err
	}
	return fresh, true, nil
}

// reencryptChannelConfig moves the ntfy password of a stored channel config
// onto the current key. An empty password is stored empty and stays that way;
// the rest of the config is passed through untouched.
func reencryptChannelConfig(enc *Encryptor, raw string) (string, bool, error) {
	var config map[string]any
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return "", false, fmt.Errorf("read the config: %w", err)
	}
	password, _ := config["password"].(string)
	if password == "" {
		return raw, false, nil
	}
	newPassword, changed, err := reencrypt(enc, password)
	if err != nil {
		return "", false, err
	}
	if !changed {
		return raw, false, nil
	}
	config["password"] = newPassword
	encoded, err := json.Marshal(config)
	if err != nil {
		return "", false, fmt.Errorf("write the config: %w", err)
	}
	return string(encoded), true, nil
}

// rekeyAcmeEntry is one directory's account as the setting stores it, the same
// shape the ACME manager writes.
type rekeyAcmeEntry struct {
	Key        string `json:"key"`
	KeyHint    string `json:"key_hint"`
	AccountURL string `json:"account_url"`
}

// reencryptAcmeAccounts moves every stored account key onto the current key.
func reencryptAcmeAccounts(enc *Encryptor, raw string) (string, bool, error) {
	accounts := make(map[string]rekeyAcmeEntry)
	if err := json.Unmarshal([]byte(raw), &accounts); err != nil {
		return "", false, fmt.Errorf("read the ACME accounts: %w", err)
	}
	changedAny := false
	for dir, entry := range accounts {
		if entry.Key == "" {
			continue
		}
		newKey, changed, err := reencrypt(enc, entry.Key)
		if err != nil {
			return "", false, fmt.Errorf("the key of %s: %w", dir, err)
		}
		if changed {
			entry.Key = newKey
			accounts[dir] = entry
			changedAny = true
		}
	}
	if !changedAny {
		return raw, false, nil
	}
	encoded, err := json.Marshal(accounts)
	if err != nil {
		return "", false, fmt.Errorf("write the ACME accounts: %w", err)
	}
	return string(encoded), true, nil
}

// RotateKeyFile adds a fresh key to the key file and makes it the current one,
// and returns the id of the new key. The old key stays in the file, so every
// value it encrypted keeps decrypting; Rekey then moves them onto the new key,
// and only once nothing is encrypted under the old key is it free to be
// removed from the file.
//
// It refuses to run while DDNS_CRYPTO_KEY is set: the variable shadows the
// file, and a rotation the running deployment would never see is a trap.
func RotateKeyFile(keyFile string) (string, error) {
	if os.Getenv("DDNS_CRYPTO_KEY") != "" {
		return "", fmt.Errorf("DDNS_CRYPTO_KEY is set and shadows the key file %s; unset it before rotating", keyFile)
	}
	if keyFile == "" {
		keyFile = "data/secret.key"
	}

	var ring *KeyRing
	if raw, err := os.ReadFile(keyFile); err == nil {
		ring, err = loadKeyRingFromFile(keyFile, raw)
		if err != nil {
			return "", err
		}
	} else if errors.Is(err, os.ErrNotExist) {
		key, err := GenerateKey()
		if err != nil {
			return "", err
		}
		ring = SingleKeyRing(key)
	} else {
		return "", fmt.Errorf("read the key file: %w", err)
	}

	key, err := GenerateKey()
	if err != nil {
		return "", err
	}
	id := KeyID(key)
	ring.keys[id] = key
	ring.current = id
	if err := writeKeyRing(keyFile, ring); err != nil {
		return "", err
	}
	slog.Info("the encryption key was rotated", "file", keyFile, "current", id, "keys", len(ring.keys))
	return id, nil
}

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadEncryptionDefaults(t *testing.T) {
	dir := t.TempDir()

	cfg, err := Load(writeConfig(t, "db:\n  path: "+filepath.Join(dir, "mocn.db")+"\n"))
	if err != nil {
		t.Fatal(err)
	}

	if k := cfg.Encryption.Key; k.Type != KeyTypeFile || k.File.Path != filepath.Join(dir, "encryption.key") ||
		cfg.Encryption.PreviousKey != nil {
		t.Fatalf("Encryption = %+v", cfg.Encryption)
	}
}

func TestLoadEncryption(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "current.key")
	previous := filepath.Join(dir, "previous.key")
	pin := filepath.Join(dir, "hsm.pin")
	library := filepath.Join(dir, "libhsm.so")

	for path, content := range map[string]string{
		key: "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=\n", previous: "ZmVkY2JhOTg3NjU0MzIxMGZlZGNiYTk4NzY1NDMyMTA=\n",
		pin: "1234", library: "",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	db := "db:\n  path: " + filepath.Join(dir, "mocn.db") + "\n"

	cfg, err := Load(writeConfig(t, db+"encryption:\n  key:\n    file:\n      path: "+key+
		"\n  previous_key:\n    file:\n      path: "+previous+"\n"))
	if err != nil {
		t.Fatal(err)
	}

	if cfg.Encryption.Key.File.Path != key || cfg.Encryption.PreviousKey == nil ||
		cfg.Encryption.PreviousKey.Type != KeyTypeFile || cfg.Encryption.PreviousKey.File.Path != previous {
		t.Fatalf("Encryption = %+v", cfg.Encryption)
	}

	hsm := "encryption:\n  key:\n    type: pkcs11\n    pkcs11:\n      library: " + library + "\n      token_label: t\n" +
		"      pin_file: " + pin + "\n      key_label: k\n      mechanism: rsa-oaep\n"

	cfg, err = Load(writeConfig(t, db+hsm))
	if err != nil {
		t.Fatal(err)
	}

	if p := cfg.Encryption.Key.PKCS11; cfg.Encryption.Key.Type != KeyTypePKCS11 || p == nil || p.KeyLabel != "k" ||
		p.TokenLabel != "t" || p.Mechanism != "rsa-oaep" {
		t.Fatalf("Encryption = %+v", cfg.Encryption)
	}

	tests := map[string]struct {
		content string
		want    string
	}{
		"unknown type": {"encryption:\n  key:\n    type: kms\n", "encryption.key.type"},
		"missing previous key": {
			"encryption:\n  previous_key:\n    file:\n      path: " + filepath.Join(dir, "none.key") + "\n",
			"encryption.previous_key.file.path",
		},
		"same key twice": {
			"encryption:\n  key:\n    file:\n      path: " + key + "\n  previous_key:\n    file:\n      path: " + key + "\n",
			"must not be encryption.key",
		},
		"pkcs11 without label": {strings.Replace(hsm, "      key_label: k\n", "", 1), "key_label is required"},
		"pkcs11 bad mechanism": {strings.Replace(hsm, "rsa-oaep", "rsa-pkcs1", 1), "mechanism"},
		"pkcs11 token and slot": {
			strings.Replace(hsm, "token_label: t\n", "token_label: t\n      slot: 1\n", 1),
			"one of token_label or slot",
		},
		"pkcs11 relative library": {strings.Replace(hsm, library, "libhsm.so", 1), "absolute path"},
		"file with pkcs11":        {"encryption:\n  key:\n    pkcs11:\n      library: " + library + "\n", "type is \"file\""},
		"old kebab key":           {"encryption:\n  previous-key:\n    file:\n      path: " + previous + "\n", "parse config"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, db+tc.content))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load error = %v, want %q", err, tc.want)
			}
		})
	}
}

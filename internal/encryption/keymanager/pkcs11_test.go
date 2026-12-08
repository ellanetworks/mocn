package keymanager_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/ellanetworks/mocn/internal/encryption"
	"github.com/ellanetworks/mocn/internal/encryption/keymanager"
	"github.com/ellanetworks/mocn/internal/encryption/softhsmtest"
)

func softHSMKey(t *testing.T, mechanism, label string) keymanager.KeySource {
	t.Helper()

	tok := softhsmtest.Open(t)

	if mechanism == encryption.MechanismRSAOAEP {
		tok.RSA(t, label, encryption.MinRSAKeyBits)
	} else {
		tok.AES(t, label, encryption.KeySize)
	}

	return keymanager.KeySource{Type: keymanager.TypePKCS11, PKCS11: &encryption.PKCS11Config{
		Library: tok.Library, TokenLabel: tok.Label, PINFile: tok.PINFile, KeyLabel: label, Mechanism: mechanism,
	}}
}

func realHSMKey(t *testing.T) keymanager.KeySource {
	t.Helper()

	cfg := encryption.PKCS11Config{
		Library: os.Getenv("ELLA_PKCS11_LIBRARY"), TokenLabel: os.Getenv("ELLA_PKCS11_TOKEN"),
		PINFile: os.Getenv("ELLA_PKCS11_PIN_FILE"), KeyLabel: os.Getenv("ELLA_PKCS11_KEY"),
		Mechanism: os.Getenv("ELLA_PKCS11_MECHANISM"),
	}

	if cfg.Library == "" {
		t.Skip("set ELLA_PKCS11_LIBRARY, _TOKEN, _PIN_FILE, _KEY and _MECHANISM to test a token")
	}

	return keymanager.KeySource{Type: keymanager.TypePKCS11, PKCS11: &cfg}
}

func hsmKeys(t *testing.T) map[string]func(*testing.T, string) keymanager.KeySource {
	t.Helper()

	return map[string]func(*testing.T, string) keymanager.KeySource{
		"softhsm-aes-gcm": func(t *testing.T, label string) keymanager.KeySource {
			return softHSMKey(t, encryption.MechanismAESGCM, label)
		},
		"softhsm-rsa-oaep": func(t *testing.T, label string) keymanager.KeySource {
			return softHSMKey(t, encryption.MechanismRSAOAEP, label)
		},
		"token": func(t *testing.T, _ string) keymanager.KeySource { return realHSMKey(t) },
	}
}

func TestStartOnAnHSM(t *testing.T) {
	for name, key := range hsmKeys(t) {
		t.Run(name, func(t *testing.T) {
			k := key(t, "start-"+name)
			n := open(t, t.TempDir(), k, nil)

			st := n.keys.Status()
			if !st.Initialized || st.Locked || st.Fingerprint == "" {
				t.Fatalf("status = %+v", st)
			}

			want := secrets(t, n)
			createPSKOperator(t, n.db)

			if _, err := n.keys.Rotate(t.Context()); err != nil {
				t.Fatal(err)
			}

			if err := n.keys.Tidy(t.Context()); err != nil {
				t.Fatal(err)
			}

			n = reopen(t, n, k, nil)

			if st := n.keys.Status(); st.Locked || st.ActiveTerm != 2 {
				t.Fatalf("status after a restart = %+v", st)
			}

			if got := secrets(t, n); !bytes.Equal(got.JWT, want.JWT) {
				t.Fatal("the JWT secret changed")
			}

			if o := operator(t, n.db); o.IPsec.PSK != "a-pre-shared-key-of-16+" {
				t.Fatalf("operator = %+v", o)
			}

			if _, err := os.Stat(filepath.Join(n.dir, keymanager.DefaultKeyFile)); !os.IsNotExist(err) {
				t.Fatalf("a key file exists with an HSM key: %v", err)
			}
		})
	}
}

func TestChangeFromAKeyFileToAnHSM(t *testing.T) {
	for name, key := range hsmKeys(t) {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			keyPath := filepath.Join(dir, keymanager.DefaultKeyFile)
			n := open(t, dir, fileKey(keyPath), nil)
			want := secrets(t, n)
			createPSKOperator(t, n.db)

			hsm := key(t, "change-"+name)
			previous := fileKey(keyPath)
			n = reopen(t, n, hsm, &previous)

			if n.keys.Status().Locked {
				t.Fatalf("status during the change = %+v", n.keys.Status())
			}

			probe, err := encryption.LoadPKCS11Key(*hsm.PKCS11)
			if err != nil {
				t.Fatal(err)
			}

			target := probe.Fingerprint()
			probe.Zeroize()

			changeKey(t, n, target)

			n = reopen(t, n, hsm, nil)

			if st := n.keys.Status(); st.Locked || st.Fingerprint != target {
				t.Fatalf("status on the HSM key only = %+v", st)
			}

			if got := secrets(t, n); !bytes.Equal(got.JWT, want.JWT) {
				t.Fatal("the JWT secret changed")
			}

			if o := operator(t, n.db); o.IPsec.PSK != "a-pre-shared-key-of-16+" || o.SecretsErr != nil {
				t.Fatalf("operator = %+v", o)
			}
		})
	}
}

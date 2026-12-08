package dbtest

import (
	"testing"

	"github.com/ellanetworks/mocn/internal/db"
	"github.com/ellanetworks/mocn/internal/encryption"
)

const KeyFile = "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="

func Unlock(t testing.TB, d *db.DB) *encryption.Keys {
	t.Helper()

	k, err := encryption.ParseFileKey([]byte(KeyFile))
	if err != nil {
		t.Fatal(err)
	}

	keys := &encryption.Keys{}
	d.SetKeys(keys)

	st, err := d.EncryptionKeys(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if st.Initialized() {
		keyring, err := encryption.Unlock(k, st.Wraps, st.Keyring, st.KeyringID)
		if err != nil {
			t.Fatal(err)
		}

		keys.Install(keyring)

		return keys
	}

	sealed, keyring, err := encryption.Initialize(k)
	if err != nil {
		t.Fatal(err)
	}

	keys.Install(keyring)

	if err := d.InitializeEncryption(t.Context(), sealed); err != nil {
		t.Fatal(err)
	}

	return keys
}

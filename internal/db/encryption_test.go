package db

import (
	"bytes"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/ellanetworks/mocn/internal/encryption"
)

const testPSK = "a-pre-shared-key-of-16+"

func pskOperator(name string) Operator {
	o := operatorB()
	o.Name = name
	o.IPsec = &IPsec{
		SeGWAddress: "segw." + name, Auth: IPsecPSK, PSK: testPSK, InnerIPv4: netip.MustParseAddr("192.0.2.10"),
	}

	return o
}

func rawColumn(t *testing.T, d *DB, query string, args ...any) []byte {
	t.Helper()

	var v []byte
	if err := d.writer.QueryRowContext(t.Context(), query, args...).Scan(&v); err != nil {
		t.Fatal(err)
	}

	return v
}

func TestSecretsAreEncryptedOnDisk(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := openTestDB(t)

	o := createTestOperator(t, d, pskOperator("Operator B"))

	if err := d.SaveIPsecCertificate(ctx, o.ID, OperatorCertificate{
		Origin: CertificateImported, PrivateKey: []byte("private key"), Chain: "chain",
		CSRPrivateKey: []byte("csr key"), CSR: "csr",
	}); err != nil {
		t.Fatal(err)
	}

	oidc := testOIDC()
	if err := d.UpdateOIDC(ctx, oidc); err != nil {
		t.Fatal(err)
	}

	secrets, err := d.Secrets(ctx)
	if err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		query string
		plain []byte
	}{
		{`SELECT secret FROM jwt_secret`, secrets.JWT},
		{`SELECT key FROM oidc_cookie_key`, secrets.OIDCCookieKey},
		{`SELECT client_secret FROM oidc`, []byte(oidc.ClientSecret)},
		{`SELECT psk FROM operator_ipsec`, []byte(testPSK)},
		{`SELECT private_key FROM operator_ipsec_certificates`, []byte("private key")},
		{`SELECT csr_private_key FROM operator_ipsec_certificates`, []byte("csr key")},
	} {
		raw := rawColumn(t, d, c.query)
		if _, err := encryption.Term(raw); err != nil || bytes.Contains(raw, c.plain) {
			t.Errorf("%s = %x: not encrypted (%v)", c.query, raw, err)
		}
	}

	got, err := d.GetOperator(ctx, o.Name)
	if err != nil || got.IPsec.PSK != testPSK || string(got.Certificate.PrivateKey) != "private key" ||
		string(got.Certificate.CSRPrivateKey) != "csr key" || got.SecretsErr != nil {
		t.Fatalf("GetOperator = %+v, %v", got, err)
	}

	if o, err := d.GetOIDC(ctx); err != nil || o.ClientSecret != oidc.ClientSecret || o.ClientSecretLocked {
		t.Fatalf("GetOIDC = %+v, %v", o, err)
	}
}

func TestASecretCopiedToAnotherOperatorIsLeftOut(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := openTestDB(t)

	a := createTestOperator(t, d, pskOperator("Operator A"))
	b := pskOperator("Operator B")
	b.PLMNs = []PLMN{{MCC: "999", MNC: "71"}}
	b.MMEs = []CoreNode{{TNLAddresses: []string{"10.0.3.1"}}}
	b.IPsec.InnerIPv4 = netip.MustParseAddr("192.0.2.11")
	b.IPsec.PSK = "another-pre-shared-key"
	b = createTestOperator(t, d, b)

	if _, err := d.writer.ExecContext(ctx, `UPDATE operator_ipsec SET psk = (SELECT psk FROM operator_ipsec
		WHERE operator_id = ?) WHERE operator_id = ?`, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}

	got, err := d.GetOperator(ctx, b.Name)
	if err != nil || got.IPsec.PSK != "" || !errors.Is(got.SecretsErr, encryption.ErrAuthentication) {
		t.Fatalf("GetOperator with a moved PSK = %+v, %v", got, err)
	}

	if o, err := d.GetOperator(ctx, a.Name); err != nil || o.IPsec.PSK != testPSK {
		t.Fatalf("GetOperator of the original = %+v, %v", o, err)
	}
}

func TestLockedReadsLeaveSecretsOutAndWritesFail(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	d := openTestDB(t)
	o := createTestOperator(t, d, pskOperator("Operator B"))

	if err := d.UpdateOIDC(ctx, testOIDC()); err != nil {
		t.Fatal(err)
	}

	d.SetKeys(&encryption.Keys{})

	ops, err := d.ListOperators(ctx)
	if err != nil || len(ops) != 1 || ops[0].IPsec.PSK != "" || !errors.Is(ops[0].SecretsErr, encryption.ErrLocked) {
		t.Fatalf("ListOperators while locked = %+v, %v", ops, err)
	}

	if got, err := d.GetOIDC(ctx); err != nil || got.ClientSecret != "" || !got.ClientSecretLocked {
		t.Fatalf("GetOIDC while locked = %+v, %v", got, err)
	}

	if _, err := d.Secrets(ctx); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("Secrets while locked = %v", err)
	}

	o.IPsec.PSK = "a-new-pre-shared-key"
	if err := d.UpdateOperator(ctx, o); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("UpdateOperator while locked = %v", err)
	}

	if err := d.UpdateOIDC(ctx, testOIDC()); !errors.Is(err, encryption.ErrLocked) {
		t.Fatalf("UpdateOIDC while locked = %v", err)
	}
}

func TestUpgradeEncryptsExistingSecrets(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "mocn.db")

	d, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}

	jwt := bytes.Repeat([]byte{7}, secretLength)
	cookie := bytes.Repeat([]byte{8}, secretLength)

	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`DROP TABLE signalling_message_settings; DROP TABLE encryption_terms; DROP TABLE encryption_keyring;
			DROP TABLE encryption_root_wraps; DROP TABLE traffic; DROP TABLE traffic_operators; DROP TABLE traffic_settings;
			ALTER TABLE operator_ipsec DROP COLUMN additional_key_exchange; PRAGMA user_version = 4`, nil},
		{`INSERT INTO jwt_secret (id, secret) VALUES (1, ?)`, []any{jwt}},
		{`INSERT INTO oidc_cookie_key (id, key) VALUES (1, ?)`, []any{cookie}},
		{`UPDATE oidc SET client_secret = 'a client secret' WHERE id = 1`, nil},
		{`INSERT INTO operators (name) VALUES ('Operator B')`, nil},
		{`INSERT INTO operator_ipsec (operator_id, segw_address, auth, psk, inner_ipv4) VALUES (1, 'segw', 'psk', ?,
			'192.0.2.10')`, []any{testPSK}},
		{`INSERT INTO operator_ipsec_certificates (operator_id, origin, private_key, chain) VALUES (1, 'imported', ?,
			'chain')`, []any{[]byte("private key")}},
	} {
		if _, err := d.writer.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	if d, err = Open(ctx, path); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = d.Close() })

	unlockTestDB(t, d)

	s, err := d.Secrets(ctx)
	if err != nil || !bytes.Equal(s.JWT, jwt) || !bytes.Equal(s.OIDCCookieKey, cookie) {
		t.Fatalf("Secrets after the upgrade = %+v, %v", s, err)
	}

	if o, err := d.GetOIDC(ctx); err != nil || o.ClientSecret != "a client secret" {
		t.Fatalf("GetOIDC after the upgrade = %+v, %v", o, err)
	}

	o, err := d.GetOperator(ctx, "Operator B")
	if err != nil || o.IPsec.PSK != testPSK || string(o.Certificate.PrivateKey) != "private key" || o.SecretsErr != nil {
		t.Fatalf("GetOperator after the upgrade = %+v, %v", o, err)
	}

	for _, q := range []string{
		`SELECT secret FROM jwt_secret`, `SELECT key FROM oidc_cookie_key`, `SELECT client_secret FROM oidc`,
		`SELECT psk FROM operator_ipsec`, `SELECT private_key FROM operator_ipsec_certificates`,
	} {
		if _, err := encryption.Term(rawColumn(t, d, q)); err != nil {
			t.Errorf("%s is not encrypted after the upgrade: %v", q, err)
		}
	}
}

func TestInitializeEncryptionOnlyOnce(t *testing.T) {
	t.Parallel()

	d := openTestDB(t)

	sealed, keyring, err := encryption.Initialize(testKey(t))
	if err != nil {
		t.Fatal(err)
	}

	keyring.Zeroize()

	if err := d.InitializeEncryption(t.Context(), sealed); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("a second InitializeEncryption = %v", err)
	}
}

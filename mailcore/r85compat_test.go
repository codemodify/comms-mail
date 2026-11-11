package mailcore

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	pkcs12 "goframework.io/cryptography-pkcs12"
)

// What comms-mail wrote before R85, with ProtonMail's go-crypto v1.5.2 and
// go-pkcs12 v0.7.3 (testdata/r85, made by a program calling them as
// pgpown.go and smimeown.go did): it reads the same on goframework's
// cryptography-openpgp and cryptography-pkcs12. Test keys only.

func r85(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/r85/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestR85OldOpenPGPReads(t *testing.T) {
	smtp := startFakeSMTP(t)
	st, _ := sendingStore(t, smtp)
	if err := st.UseKeys(FormatOpenPGP, StoreEncrypted, "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	// the key as it was kept: its secret part unprotected
	if n, err := st.ImportPGP(r85(t, "ada-secret.asc"), nil); err != nil || n != 1 {
		t.Fatalf("kept key: %d %v", n, err)
	}
	own := st.keys().own(FormatOpenPGP, "ada@example.com")
	if len(own) != 1 {
		t.Fatalf("own %+v", own)
	}
	// its public half as indexed: the same key
	ring, err := pgpReadKeys(r85(t, "ada-public.asc"))
	if err != nil || pgpFingerprint(ring[0]) != own[0].ID {
		t.Fatalf("public: %v", err)
	}
	// a signature it made
	c := st.pgpVerifyDetached(r85(t, "signed.txt"), r85(t, "signed.txt.asc"), "ada@example.com")
	if c.Status != "valid" || c.Trust != "verified" || c.Hash != "SHA-256" || c.Algorithm != "EdDSA" {
		t.Fatalf("signature: %+v", c)
	}
	if c := st.pgpVerifyDetached(append(r85(t, "signed.txt"), 'x'), r85(t, "signed.txt.asc"), "ada@example.com"); c.Status != "bad" {
		t.Fatalf("altered: %+v", c)
	}
	// a message signed and encrypted to it
	content, sig, with, err := st.pgpDecrypt(r85(t, "encrypted.asc"), "ada@example.com")
	if err != nil || !bytes.Contains(content, []byte("the blue door")) || sig == nil || sig.Status != "valid" || with == "" {
		t.Fatalf("encrypted: %v %q %+v", err, content, sig)
	}
	ec := pgpEncryption(r85(t, "encrypted.asc"))
	if ec.Integrity != "mdc" || len(ec.Recipients) != 1 || ec.Recipients[0].Algorithm != "ECDH" {
		t.Fatalf("envelope %+v", ec)
	}
	// a backup locked with a passphrase
	if _, err := st.ImportPGP(r85(t, "backup.asc"), nil); err != errPassphraseNeeded {
		t.Fatalf("backup without its passphrase: %v", err)
	}
	if _, err := st.ImportPGP(r85(t, "backup.asc"), []byte("not it")); err == nil || !strings.Contains(err.Error(), "does not open") {
		t.Fatalf("backup, a wrong passphrase: %v", err)
	}
	if n, err := st.ImportPGP(r85(t, "backup.asc"), []byte("a backup passphrase")); err != nil || n != 1 {
		t.Fatalf("backup: %d %v", n, err)
	}
	// and a backup made now opens with the same passphrase rules
	data, err := st.ExportPGPBackup(own[0].ID, []byte("another backup passphrase"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ImportPGP(data, []byte("another backup passphrase")); err != nil {
		t.Fatal(err)
	}
}

func TestR85OldSMIMEBackupReads(t *testing.T) {
	key, cert, chain, err := pkcs12.Decode(r85(t, "smime-backup.p12"), "a backup passphrase")
	if err != nil || key == nil || len(chain) != 0 || !bytes.Equal(cert.Raw, r85(t, "smime-cert.der")) {
		t.Fatalf("%v", err)
	}
	if _, _, _, err := pkcs12.Decode(r85(t, "smime-backup.p12"), "not it"); !errors.Is(err, pkcs12.ErrIncorrectPassword) {
		t.Fatal(err)
	}
	smtp := startFakeSMTP(t)
	st, _ := sendingStore(t, smtp)
	if err := st.UseKeys(FormatSMIME, StoreEncrypted, "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if n, err := st.ImportKeys(FormatSMIME, r85(t, "smime-backup.p12"), []byte("a backup passphrase")); err != nil || n != 1 {
		t.Fatalf("import: %d %v", n, err)
	}
}

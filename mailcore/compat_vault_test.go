package mailcore

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// testdata/compat was written by comms-mail at 8261dd3 (2026-11-11), the
// last code on golang.org/x/crypto's argon2: Argon2id keys from
// argon2.IDKey (40, over the costs a vault file may record) and two vaults
// made by Vault.Create, at the real cost and at the tests'. What that code
// made, this code reads.

func TestVaultKeysAsXCryptoDerivedThem(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "compat", "argon2id.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Passphrase string `json:"passphrase"`
		Salt       string `json:"salt"`
		Time       uint32 `json:"time"`
		MemoryKiB  uint32 `json:"memoryKiB"`
		Threads    uint8  `json:"threads"`
		Key        string `json:"key"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) != 40 {
		t.Fatalf("%d vectors", len(vectors))
	}
	for _, v := range vectors {
		salt, _ := hex.DecodeString(v.Salt)
		want, _ := hex.DecodeString(v.Key)
		got, err := deriveVaultKey(v.Passphrase, kdfParams{Name: "argon2id", Salt: salt, Time: v.Time, MemoryKiB: v.MemoryKiB, Threads: v.Threads})
		if err != nil {
			t.Errorf("%+v: %v", v, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("t=%d m=%d p=%d %q: %x, x/crypto gave %x", v.Time, v.MemoryKiB, v.Threads, v.Passphrase, got, want)
		}
	}
}

func TestVaultsMadeBeforeOpen(t *testing.T) {
	for _, name := range []string{"vault-real.json", "vault-test.json"} {
		raw, err := os.ReadFile(filepath.Join("testdata", "compat", name))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "vault.json")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		v := OpenVault(path)
		if err := v.Unlock("not the passphrase"); err != ErrWrongPassphrase {
			t.Fatalf("%s: a wrong passphrase: %v", name, err)
		}
		if err := v.Unlock("correct horse battery"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got, _ := v.Get("pass/home/imap"); got != "s3cret-imap" {
			t.Fatalf("%s: %q", name, got)
		}
		if got, _ := v.Get("oauth/home"); got != "tok-ünï" {
			t.Fatalf("%s: %q", name, got)
		}
		// Written again at its own cost, and read again.
		if err := v.Update(map[string]string{"more": "x"}); err != nil {
			t.Fatal(err)
		}
		v.Lock()
		if err := v.Unlock("correct horse battery"); err != nil {
			t.Fatalf("%s after a write: %v", name, err)
		}
	}
}

// A vault whose memory is under 8 KiB a lane, which x/crypto took (and
// gave a key RFC 9106 has not) and comms-mail never wrote, is refused as
// unreadable rather than opened wrong.
func TestVaultCostBelowRFC9106IsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vault.json")
	raw := `{"version":1,"kdf":{"name":"argon2id","salt":"MDEyMzQ1Njc4OWFiY2RlZg==","time":1,"memoryKiB":16,"threads":4},"nonce":"AAAAAAAAAAAAAAAA","data":"AA=="}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := OpenVault(path).Unlock("correct horse battery"); err == nil || err == ErrWrongPassphrase {
		t.Fatalf("got %v", err)
	}
}

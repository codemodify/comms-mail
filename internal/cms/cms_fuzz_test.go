package cms

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/pem"
	"os"
	"testing"
	"time"
)

// fuzzSeeds are messages to start from: the streamed (BER) fixture
// openssl wrote, and messages this package signs and encrypts for the
// test identities, attached and detached, to RSA and EC keys.
func fuzzSeeds(f *testing.F) [][]byte {
	f.Helper()
	p, err := makePKI()
	if err != nil {
		f.Fatal(err)
	}
	var out [][]byte
	if raw, err := os.ReadFile("testdata/test-only-streamed.p7m"); err == nil {
		out = append(out, raw)
	} else {
		f.Fatal(err)
	}
	when := time.Date(2026, 11, 12, 10, 0, 0, 0, time.UTC)
	for _, id := range []identity{p.rsa, p.p256} {
		for _, detached := range []bool{false, true} {
			der, err := Sign(testContent, id.cert, id.key, SignOptions{Detached: detached, Chain: []*x509.Certificate{p.ca.cert}, SigningTime: when, Digest: crypto.SHA384})
			if err != nil {
				f.Fatal(err)
			}
			out = append(out, der)
		}
	}
	for _, to := range [][]*x509.Certificate{{p.rsa.cert}, {p.p256.cert}, {p.rsa.cert, p.p256.cert}} {
		der, err := Encrypt(testContent, to)
		if err != nil {
			f.Fatal(err)
		}
		out = append(out, der)
	}
	return out
}

// FuzzToDER rewrites BER as DER, as every message is read: indefinite
// lengths and OCTET STRINGs in pieces made whole. What it gives is DER,
// so rewriting it again changes nothing.
func FuzzToDER(f *testing.F) {
	for _, s := range fuzzSeeds(f) {
		f.Add(s)
	}
	f.Add([]byte{0x30, 0x80, 0x24, 0x80, 0x04, 0x01, 'a', 0x04, 0x00, 0x00, 0x00, 0x00, 0x00})
	f.Fuzz(func(t *testing.T, ber []byte) {
		_, _ = ContentType(ber)
		der, err := toDER(ber)
		if err != nil {
			return
		}
		again, err := toDER(der)
		if err != nil || !bytes.Equal(again, der) {
			t.Fatalf("toDER(toDER(%x)) = %x, %v; want %x", ber, again, err, der)
		}
	})
}

// FuzzVerify checks a signed message, attached and against detached
// content: certificates, signer infos, signed attributes and their DER
// order, digests and signatures, as a received S/MIME signature is read.
func FuzzVerify(f *testing.F) {
	for _, s := range fuzzSeeds(f) {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, der []byte) {
		_, _ = Verify(der, nil)
		_, _ = Verify(der, testContent)
	})
}

// FuzzDecrypt opens an enveloped message for an RSA key (key transport)
// and an EC one (key agreement): recipient infos, key unwrapping, and
// AES-CBC and AES-GCM content, as a received S/MIME message is opened.
func FuzzDecrypt(f *testing.F) {
	for _, s := range fuzzSeeds(f) {
		f.Add(s)
	}
	p, err := makePKI()
	if err != nil {
		f.Fatal(err)
	}
	fixCert, fixKey := fuzzFixtureIdentity(f)
	f.Fuzz(func(t *testing.T, der []byte) {
		_, _ = Decrypt(der, p.rsa.cert, p.rsaKey)
		_, _ = Decrypt(der, p.p256.cert, p.p256Key)
		_, _ = Decrypt(der, fixCert, fixKey)
	})
}

// fuzzFixtureIdentity is the certificate and key the streamed fixture is
// encrypted to (readFixtureIdentity, for a fuzz target).
func fuzzFixtureIdentity(f *testing.F) (*x509.Certificate, crypto.PrivateKey) {
	f.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile("testdata/" + name)
		if err != nil {
			f.Fatal(err)
		}
		block, _ := pem.Decode(b)
		if block == nil {
			f.Fatalf("%s: no PEM block", name)
		}
		return block.Bytes
	}
	cert, err := x509.ParseCertificate(read("test-only-cert.pem"))
	if err != nil {
		f.Fatal(err)
	}
	key, err := x509.ParsePKCS8PrivateKey(read("test-only-key.pem"))
	if err != nil {
		f.Fatal(err)
	}
	return cert, key
}

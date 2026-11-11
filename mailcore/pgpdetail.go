package mailcore

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	openpgp "goframework.io/cryptography-openpgp"
	"goframework.io/cryptography-openpgp/armor"
	"goframework.io/cryptography-openpgp/message"
	"goframework.io/cryptography-openpgp/packet"
)

// What comms-mail's own engine says of an OpenPGP message besides whether
// it holds: whom it is encrypted to and how, read from its packets before
// anything is opened; when and with what a signature was made, and the
// key that made it — as secretvault's report says them.

// pgpEncryption is an OpenPGP message's encrypted layer as its packets
// say it: a recipient for each key, and a passphrase; the integrity, and
// with AEAD the cipher and its mode.
func pgpEncryption(data []byte) EncryptionCheck {
	ec := EncryptionCheck{Format: FormatOpenPGP}
	in := io.Reader(bytes.NewReader(data))
	if armor.IsArmored(data) {
		block, err := armor.Decode(bytes.NewReader(data))
		if err != nil {
			return ec
		}
		in = block.Body
	}
	e, err := message.ReadEnvelope(in)
	if e == nil {
		return ec
	}
	for _, k := range e.Recipients {
		if k.Passphrase {
			ec.Recipients = append(ec.Recipients, Recipient{Passphrase: true})
			continue
		}
		r := Recipient{Algorithm: pgpAlgoName(k.Algorithm)}
		switch {
		case len(k.Fingerprint) > 0:
			r.Fingerprint = strings.ToUpper(hex.EncodeToString(k.Fingerprint))
		case k.KeyID == 0:
			r.KeyID = "hidden" // a recipient the message does not name
		default:
			r.KeyID = fmt.Sprintf("%016X", k.KeyID)
		}
		ec.Recipients = append(ec.Recipients, r)
	}
	if err != nil {
		return ec
	}
	switch e.Version {
	case 2:
		ec.Integrity = "aead"
		ec.Cipher = strings.TrimSpace(pgpCipherName(e.Cipher) + " " + pgpModeName(e.Mode))
	case 20:
		ec.Integrity = "aead"
	case 1:
		ec.Integrity = "mdc"
	default:
		ec.Integrity = "none"
	}
	return ec
}

func pgpAlgoName(a packet.PublicKeyAlgorithm) string {
	switch a {
	case packet.RSA, packet.RSAEncryptOnly, packet.RSASignOnly:
		return "RSA"
	case packet.Elgamal:
		return "ElGamal"
	case packet.DSA:
		return "DSA"
	case packet.ECDH:
		return "ECDH"
	case packet.ECDSA:
		return "ECDSA"
	case packet.EdDSALegacy:
		return "EdDSA"
	case packet.X25519:
		return "X25519"
	case packet.X448:
		return "X448"
	case packet.Ed25519:
		return "Ed25519"
	case packet.Ed448:
		return "Ed448"
	// the post-quantum composites (draft-ietf-openpgp-pqc), named though
	// not read (R85)
	case 35:
		return "ML-KEM-768 + X25519"
	case 36:
		return "ML-KEM-1024 + X448"
	case 30:
		return "ML-DSA-65 + Ed25519"
	case 31:
		return "ML-DSA-87 + Ed448"
	}
	return fmt.Sprintf("algorithm %d", a)
}

func pgpCipherName(c packet.Cipher) string {
	switch c {
	case packet.AES128:
		return "AES-128"
	case packet.AES192:
		return "AES-192"
	case packet.AES256:
		return "AES-256"
	case packet.CAST5:
		return "CAST5"
	case packet.TripleDES:
		return "3DES"
	}
	return ""
}

func pgpModeName(m packet.AEAD) string {
	switch m {
	case packet.OCB:
		return "OCB"
	case packet.GCM:
		return "GCM"
	case packet.EAX:
		return "EAX"
	}
	return ""
}

// pgpSignatureDetail fills in when v's signature was made and with what,
// and the key that made it: its size and its dates.
func pgpSignatureDetail(c *SignatureCheck, v *openpgp.Verification) {
	p := v.Signature
	if p == nil {
		return
	}
	c.SignedAt = p.Created
	c.Hash = p.Hash.CryptoHash().String()
	c.Algorithm = pgpAlgoName(p.Algorithm)
	if v.Key == nil || v.Signer == nil {
		return
	}
	c.KeyBits = v.Signer.BitLength()
	c.KeyCreated = v.Signer.Created
	expires := v.Key.Expires()
	for _, sub := range v.Key.Subkeys {
		if sub.Public == v.Signer && sub.Binding != nil {
			expires = time.Time{}
			if sub.Binding.KeyLifetime > 0 {
				expires = sub.Public.Created.Add(sub.Binding.KeyLifetime)
			}
		}
	}
	c.KeyExpires = expires
}

// openedPGP marks which of ec's recipients the key with opened.
func openedPGP(ec *EncryptionCheck, with string) {
	ec.OpenedWith = with
	for i := range ec.Recipients {
		ec.Recipients[i].Opened = openedBy(ec.Recipients[i], with)
	}
}

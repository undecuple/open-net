package main

// Checks against the standards the docs name for the sign-in pass (docs/standards.md has the full table):
//
//   - RFC 8032 section 7.1, TEST 1 to 3: the published Ed25519 vectors, run through crypto/ed25519 as pass.go calls it.
//     testdata/pass_vectors.jsonl is derived data (its key is made from a hashed sentence and its signatures by Go's own
//     Sign), so it checks the pass format, not Ed25519 itself; these vectors come from the RFC text.
//   - RFC 4648 section 5: the pass is base64url without padding, and a payload part written in the standard alphabet of
//     section 4 is refused as a format error even when its signature is good.
//   - RFC 8259 section 8.1: what checkPass does with bytes that are not UTF-8 inside a JSON string.

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"
)

// rfc8032Vectors are TEST 1, 2 and 3 of RFC 8032 section 7.1, copied from the RFC text. The secret keys are the RFC's own
// published examples and protect nothing.
var rfc8032Vectors = []struct {
	name, secret, public, message, signature string
}{
	{
		name:      "TEST 1",
		secret:    "9d61b19deffd5a60ba844af492ec2cc44449c5697b326919703bac031cae7f60", // gitleaks:allow RFC 8032 public test vector
		public:    "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
		message:   "",
		signature: "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b",
	},
	{
		name:      "TEST 2",
		secret:    "4ccd089b28ff96da9db6c346ec114e0f5b8a319f35aba624da8cf6ed4fb8a6fb", // gitleaks:allow RFC 8032 public test vector
		public:    "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
		message:   "72",
		signature: "92a009a9f0d4cab8720e820b5f642540a2b27b5416503f8fb3762223ebdb69da085ac1e43e15996e458f3613d0f11d8c387b2eaeb4302aeeb00d291612bb0c00",
	},
	{
		name:      "TEST 3",
		secret:    "c5aa8df43f9f837bedb7442f31dcb7b166d38535076f094b85ce3a2e0b4458f7", // gitleaks:allow RFC 8032 public test vector
		public:    "fc51cd8e6218a1a38da47ed00230f0580816ed13ba3303ac5deb911548908025",
		message:   "af82",
		signature: "6291d657deec24024827e69c3abe01a30ce548a284743a445e3680d7db5ac3ac18ff9b538d16f290ae67f760984dc6594a7c15e9716ed28dc027beceea1ec40a",
	},
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestEd25519RFC8032Section71 checks crypto/ed25519, the verifier checkPass uses, against the RFC's own vectors: the public
// key from the secret, the signature (Ed25519 is deterministic, so it must be byte for byte the RFC's), and Verify both ways.
func TestEd25519RFC8032Section71(t *testing.T) {
	for _, v := range rfc8032Vectors {
		t.Run(v.name, func(t *testing.T) {
			priv := ed25519.NewKeyFromSeed(unhex(t, v.secret))
			pub, msg, sig := unhex(t, v.public), unhex(t, v.message), unhex(t, v.signature)
			if got := priv.Public().(ed25519.PublicKey); hex.EncodeToString(got) != v.public {
				t.Fatalf("public key %x, RFC 8032 says %s", got, v.public)
			}
			if got := ed25519.Sign(priv, msg); hex.EncodeToString(got) != v.signature {
				t.Fatalf("signature %x, RFC 8032 says %s", got, v.signature)
			}
			if !ed25519.Verify(pub, msg, sig) {
				t.Fatal("the RFC's signature does not verify")
			}
			bad := append([]byte(nil), sig...)
			bad[len(bad)-1] ^= 0x01
			if ed25519.Verify(pub, msg, bad) {
				t.Fatal("a signature with one bit changed verifies")
			}
			if ed25519.Verify(pub, append(msg, 0), sig) {
				t.Fatal("the signature verifies for a longer message")
			}
		})
	}
}

// TestEd25519RefusesUnreducedS follows RFC 8032 section 5.1.7: S is read as an integer in 0 <= S < L, and a signature whose
// S is out of range is invalid. S + L describes the same point arithmetic, so a verifier that skipped the range check would
// accept it: this is the malleability the check exists for.
func TestEd25519RefusesUnreducedS(t *testing.T) {
	v := rfc8032Vectors[0]
	pub, sig := unhex(t, v.public), unhex(t, v.signature)
	l, _ := new(big.Int).SetString("7237005577332262213973186563042994240857116359379907606001950938285454250989", 10) // 2^252 + 27742317777372353535851937790883648493
	le := func(b []byte) []byte {                                                                                      // little-endian <-> big-endian
		r := make([]byte, len(b))
		for i := range b {
			r[len(b)-1-i] = b[i]
		}
		return r
	}
	s := new(big.Int).SetBytes(le(sig[32:]))
	s.Add(s, l)
	enc := s.FillBytes(make([]byte, 32))
	unreduced := append(append([]byte(nil), sig[:32]...), le(enc)...)
	if ed25519.Verify(pub, nil, unreduced) {
		t.Fatal("a signature with S + L verifies")
	}
}

// TestPassVerifiesWithRFC8032Key runs the RFC's TEST 1 key through checkPass itself: a pass it signs is accepted under its
// public key and refused under TEST 2's.
func TestPassVerifiesWithRFC8032Key(t *testing.T) {
	now := time.Unix(1800000000, 0)
	priv := ed25519.NewKeyFromSeed(unhex(t, rfc8032Vectors[0].secret))
	p := &passTool{t: t, priv: priv, cfg: &passConfig{
		keys:    map[string]ed25519.PublicKey{"k1": unhex(t, rfc8032Vectors[0].public)},
		revoked: map[string]bool{}, issuer: testIssuer, aud: testAud,
	}}
	if _, why, err := p.cfg.checkPass([]byte(p.good(now)), now); err != nil {
		t.Fatalf("refused under the RFC TEST 1 key: %s", why)
	}
	p.cfg.keys["k1"] = unhex(t, rfc8032Vectors[1].public)
	if _, why, err := p.cfg.checkPass([]byte(p.good(now)), now); err == nil || why != "signature" {
		t.Fatalf("under another key: err %v, reason %q, want a signature refusal", err, why)
	}
}

// TestPassBase64IsRFC4648Section5 checks the alphabet and padding docs/api.md gives: section 5 (base64url, "-" and "_")
// without "=". The payload part is re-encoded in the standard alphabet of section 4 ("+" and "/"), or padded, and then
// signed as sent, so the signature is good and only the encoding is wrong: the refusal must be "format".
func TestPassBase64IsRFC4648Section5(t *testing.T) {
	now := time.Unix(1800000000, 0)
	p := newPassTool(t)
	// "-" and "_" (62 and 63) come only from the last six bits of a byte that ends a group of three; in ASCII those are
	// ">" or "~" and "?". A kid of three of each puts one of each there whatever the offset, and the sub's length is chosen so
	// the payload needs padding.
	const kid = "k???>>>"
	p.cfg.keys[kid] = p.pub
	var payload []byte
	for _, sub := range []string{"github:1", "github:12", "github:123"} {
		b := []byte(fmt.Sprintf(`{"v":"v1","kid":%q,"iss":%q,"aud":%q,"sub":%q,"scope":["relay"],"iat":%d,"exp":%d}`,
			kid, testIssuer, testAud, sub, now.Unix(), now.Unix()+600))
		enc := base64.RawURLEncoding.EncodeToString(b)
		if strings.Contains(enc, "-") && strings.Contains(enc, "_") && len(b)%3 != 0 {
			payload = b
			break
		}
	}
	if payload == nil {
		t.Fatal("no payload found whose encoding uses - and _ and needs padding")
	}
	signAs := func(encPayload string) string {
		head := "v1." + encPayload
		return head + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(p.priv, []byte(head)))
	}
	if _, why, err := p.cfg.checkPass([]byte(signAs(base64.RawURLEncoding.EncodeToString(payload))), now); err != nil {
		t.Fatalf("the base64url payload is refused: %s", why)
	}
	for name, enc := range map[string]string{
		"standard alphabet, no padding (RFC 4648 section 4)": base64.RawStdEncoding.EncodeToString(payload),
		"base64url with padding":                             base64.URLEncoding.EncodeToString(payload),
		"standard alphabet with padding":                     base64.StdEncoding.EncodeToString(payload),
	} {
		t.Run(name, func(t *testing.T) {
			if _, why, err := p.cfg.checkPass([]byte(signAs(enc)), now); err == nil || why != "format" {
				t.Fatalf("err %v, reason %q, want a format refusal", err, why)
			}
		})
	}
}

// TestPassPayloadNotUTF8IsRefused pins what happens to a JSON string holding bytes that are not UTF-8 (RFC 8259 section 8.1
// requires UTF-8). Go's decoder does not refuse such a payload: it reads each bad byte as U+FFFD. Every string in a pass is
// then compared exactly with an ASCII value the host configured, so the pass is still refused, by that comparison and not as
// bad JSON. A reason of "payload" here would mean the decoder had become strict, which is also acceptable: update the test.
func TestPassPayloadNotUTF8IsRefused(t *testing.T) {
	now := time.Unix(1800000000, 0)
	p := newPassTool(t)
	for field, want := range map[string]string{"iss": "issuer", "aud": "audience", "sub": "subject", "kid": "key or version"} {
		t.Run(field, func(t *testing.T) {
			vals := map[string]string{"kid": "k1", "iss": testIssuer, "aud": testAud, "sub": "github:123"}
			vals[field] += "\xff"
			b := fmt.Sprintf(`{"v":"v1","kid":"%s","iss":"%s","aud":"%s","sub":"%s","scope":["relay"],"iat":%d,"exp":%d}`,
				vals["kid"], vals["iss"], vals["aud"], vals["sub"], now.Unix(), now.Unix()+600)
			_, why, err := p.cfg.checkPass([]byte(p.sign([]byte(b))), now)
			if err == nil {
				t.Fatal("a pass with a byte that is not UTF-8 was accepted")
			}
			if why != want && why != "payload" {
				t.Fatalf("refused for %q, want %q (or %q)", why, want, "payload")
			}
		})
	}
}

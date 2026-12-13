package std

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"hash"
	"math"
	"math/big"
	"regexp"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/core"
)

var (
	testRSAOnce sync.Once
	testRSAKey  *rsa.PrivateKey
)

// rsaTestKey generates one 2048-bit RSA key shared by every test in the package.
func rsaTestKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	testRSAOnce.Do(func() {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			panic(err)
		}
		testRSAKey = key
	})
	return testRSAKey
}

func ecTestKey(t *testing.T, curve elliptic.Curve) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func pkcs8DER(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func pemText(label string, der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: label, Bytes: der}))
}

// leadingCertPEM is a non-key PEM block that importKey must skip over.
const leadingCertPEM = "-----BEGIN CERTIFICATE-----\nTUlJQg==\n-----END CERTIFICATE-----\n"

func alg(fields ...core.ObjectField) core.HostValue { return objectOf(fields...) }

func named(name string, extra ...core.ObjectField) core.HostValue {
	return alg(append([]core.ObjectField{fieldPair("name", str(name))}, extra...)...)
}

func hashField(h string) core.ObjectField { return fieldPair("hash", str(h)) }

// importKey imports material and returns the key handle, failing on error.
func importKey(t *testing.T, ns core.HostValue, format string, material core.HostValue, algorithm core.HostValue) core.HostValue {
	t.Helper()
	idx, err := callNs(t, ns, "importKey", str(format), material, algorithm)
	if err != nil {
		t.Fatalf("importKey(%s, %+v): %v", format, algorithm, err)
	}
	if idx.Kind != core.KindString {
		t.Fatalf("importKey returned %+v", idx)
	}
	return idx
}

func signBytes(t *testing.T, ns core.HostValue, algorithm, idx core.HostValue, data string) []byte {
	t.Helper()
	sig, err := callNs(t, ns, "sign", algorithm, idx, str(data))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	if sig.Kind != core.KindBytes {
		t.Fatalf("sign returned %+v", sig)
	}
	return sig.Bytes
}

func TestCryptoRandom(t *testing.T) {
	ns := CryptoNamespace(NewMemorySecrets())
	cases := []struct {
		arg  []core.HostValue
		want int
	}{
		{[]core.HostValue{core.NumberValue(16)}, 16},
		{[]core.HostValue{core.NumberValue(1.9)}, 1},
		{[]core.HostValue{core.NumberValue(0)}, 0},
		{[]core.HostValue{core.NumberValue(-5)}, 0},
		{[]core.HostValue{core.NumberValue(math.NaN())}, 0},
		{nil, 0},
		{[]core.HostValue{core.NumberValue(maxRandomBytes)}, maxRandomBytes},
	}
	for _, tc := range cases {
		v, err := callNs(t, ns, "random", tc.arg...)
		if err != nil || v.Kind != core.KindBytes || len(v.Bytes) != tc.want {
			t.Fatalf("random(%v) = %d bytes, %v; want %d", tc.arg, len(v.Bytes), err, tc.want)
		}
	}

	// Two 32-byte draws are distinct with overwhelming probability.
	a, _ := callNs(t, ns, "random", core.NumberValue(32))
	b, _ := callNs(t, ns, "random", core.NumberValue(32))
	if bytes.Equal(a.Bytes, b.Bytes) {
		t.Fatal("random returned identical 32-byte draws")
	}

	// A length past the limit throws, including one past the int range, which
	// must not be converted to int before the check.
	for _, n := range []float64{maxRandomBytes + 1, 1e20} {
		_, err := callNs(t, ns, "random", core.NumberValue(n))
		expectThrown(t, err, "QuotaExceededError", "65536")
	}
}

func TestCryptoUUID(t *testing.T) {
	ns := CryptoNamespace(NewMemorySecrets())
	pattern := regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		v, err := callNs(t, ns, "uuid")
		if err != nil || !pattern.MatchString(v.Str) {
			t.Fatalf("uuid() = %q, %v", v.Str, err)
		}
		if seen[v.Str] {
			t.Fatalf("duplicate uuid %s", v.Str)
		}
		seen[v.Str] = true
	}
}

func TestCryptoDigest(t *testing.T) {
	secrets := NewMemorySecrets()
	ns := CryptoNamespace(secrets)
	vectors := map[string]string{
		"SHA-1":   "a9993e364706816aba3e25717850c26c9cd0d89d",
		"SHA-256": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"SHA-384": "cb00753f45a35e8bb5a03d699ac65007272c32ab0eded1631a8b605a43ff5bed8086072ba1e7cc2358baeca134c825a7",
		"SHA-512": "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
	}
	handle := secrets.Seal([]byte("abc"))
	for name, want := range vectors {
		// The hash may be named as a string, in lowercase, or as {name}.
		for _, algArg := range []core.HostValue{str(name), str(strings.ToLower(name)), named(name)} {
			for _, data := range []core.HostValue{str("abc"), core.BytesValue([]byte("abc")), str(handle)} {
				v, err := callNs(t, ns, "digest", algArg, data)
				if err != nil || hex.EncodeToString(v.Bytes) != want {
					t.Fatalf("digest(%+v, %+v) = %x, %v; want %s", algArg, data, v.Bytes, err, want)
				}
			}
		}
	}

	// Empty input hashes to the well-known empty digest.
	v, err := callNs(t, ns, "digest", str("SHA-256"), str(""))
	if err != nil || hex.EncodeToString(v.Bytes) != "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
		t.Fatalf("digest of empty = %x, %v", v.Bytes, err)
	}

	for _, bad := range []core.HostValue{str("MD5"), str("SHA-3"), named("SHA-224"), core.NumberValue(1)} {
		_, err := callNs(t, ns, "digest", bad, str("abc"))
		expectThrown(t, err, "NotSupportedError", "SHA-256")
	}
	_, err = callNs(t, ns, "digest", str("SHA-256"), core.NumberValue(1))
	expectThrown(t, err, "TypeError", "the data to digest")
	_, err = callNs(t, ns, "digest", str("SHA-256"))
	expectThrown(t, err, "TypeError", "the data to digest")
	bad := strings.Replace(handle, "_0__", "_42__", 1)
	_, err = callNs(t, ns, "digest", str("SHA-256"), str(bad))
	expectThrown(t, err, "TypeError", "no value")
}

func TestCryptoHMAC(t *testing.T) {
	secrets := NewMemorySecrets()
	ns := CryptoNamespace(secrets)

	// RFC 4231 test case 2 pins the SHA-256 output.
	idx := importKey(t, ns, "raw", str("Jefe"), named("HMAC", hashField("SHA-256")))
	sig := signBytes(t, ns, named("HMAC"), idx, "what do ya want for nothing?")
	if hex.EncodeToString(sig) != "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843" {
		t.Fatalf("HMAC-SHA-256 = %x", sig)
	}

	hashes := map[string]func() hash.Hash{"SHA-1": sha1.New, "SHA-256": sha256.New, "SHA-384": sha512.New384, "SHA-512": sha512.New}
	for name, newHash := range hashes {
		// The hash may be given as a string or {name}; the key may be a secret handle.
		keyHandle := secrets.Seal([]byte("k3y-" + name))
		for _, hashArg := range []core.ObjectField{hashField(name), fieldPair("hash", named(name))} {
			idx := importKey(t, ns, "raw", str(keyHandle), named("hmac", hashArg))
			sig := signBytes(t, ns, str("HMAC"), idx, "message")
			mac := hmac.New(newHash, []byte("k3y-"+name))
			mac.Write([]byte("message"))
			if !hmac.Equal(sig, mac.Sum(nil)) {
				t.Fatalf("%s: signature mismatch", name)
			}

			// verify accepts the right signature and rejects a tampered one or other data.
			ok, err := callNs(t, ns, "verify", str("HMAC"), idx, core.BytesValue(sig), str("message"))
			if err != nil || !ok.Bool {
				t.Fatalf("%s: verify = %+v, %v", name, ok, err)
			}
			tampered := bytes.Clone(sig)
			tampered[0] ^= 1
			for _, args := range [][2]core.HostValue{{core.BytesValue(tampered), str("message")}, {core.BytesValue(sig), str("other")}} {
				ok, err := callNs(t, ns, "verify", str("HMAC"), idx, args[0], args[1])
				if err != nil || ok.Kind != core.KindBool || ok.Bool {
					t.Fatalf("%s: verify of bad input = %+v, %v", name, ok, err)
				}
			}
		}
	}

	// sign with seal returns a handle that reveals to the signature, and verify accepts it.
	sealed, err := callNs(t, ns, "sign", named("HMAC", fieldPair("seal", core.BoolValue(true))), idx, str("what do ya want for nothing?"))
	if err != nil || sealed.Kind != core.KindString || !strings.HasPrefix(sealed.Str, "__secret_") {
		t.Fatalf("sealed sign = %+v, %v", sealed, err)
	}
	rev, err := secrets.Reveal([]byte(sealed.Str))
	if err != nil || !bytes.Equal(rev.Bytes, sig) {
		t.Fatalf("sealed signature reveals to %x, %v", rev.Bytes, err)
	}
	ok, err := callNs(t, ns, "verify", str("HMAC"), idx, sealed, str("what do ya want for nothing?"))
	if err != nil || !ok.Bool {
		t.Fatalf("verify with sealed signature = %+v, %v", ok, err)
	}

	// An unsupported or missing HMAC hash is NotSupportedError.
	for _, a := range []core.HostValue{named("HMAC", hashField("MD5")), named("HMAC")} {
		_, err := callNs(t, ns, "importKey", str("raw"), str("k"), a)
		expectThrown(t, err, "NotSupportedError", "")
	}
}

func TestCryptoRSA(t *testing.T) {
	key := rsaTestKey(t)
	ns := CryptoNamespace(NewMemorySecrets())
	der := pkcs8DER(t, key)
	materials := map[string]core.HostValue{
		"pkcs8 DER":            core.BytesValue(der),
		"pkcs8 PEM":            str(pemText("PRIVATE KEY", der)),
		"pkcs8 PEM after cert": str(leadingCertPEM + pemText("PRIVATE KEY", der)),
		"PKCS#1 PEM":           str(pemText("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(key))),
	}
	hashes := map[string]crypto.Hash{"SHA-256": crypto.SHA256, "SHA-384": crypto.SHA384, "SHA-512": crypto.SHA512}

	for label, material := range materials {
		for hashName, ch := range hashes {
			hasher := ch.New()
			hasher.Write([]byte("payload"))
			digest := hasher.Sum(nil)

			// RSASSA-PKCS1-v1_5 signatures verify with crypto/rsa.
			idx := importKey(t, ns, "pkcs8", material, named("RSASSA-PKCS1-v1_5", hashField(hashName)))
			sig := signBytes(t, ns, named("RSASSA-PKCS1-v1_5"), idx, "payload")
			if err := rsa.VerifyPKCS1v15(&key.PublicKey, ch, digest, sig); err != nil {
				t.Fatalf("%s/%s PKCS1v15: %v", label, hashName, err)
			}

			// RSA-PSS signatures use a salt as long as the hash, given or omitted.
			idx = importKey(t, ns, "pkcs8", material, named("RSA-PSS", hashField(hashName)))
			opts := &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: ch}
			for _, a := range []core.HostValue{named("RSA-PSS"), named("RSA-PSS", fieldPair("saltLength", core.NumberValue(float64(ch.Size()))))} {
				sig := signBytes(t, ns, a, idx, "payload")
				if err := rsa.VerifyPSS(&key.PublicKey, ch, digest, sig, opts); err != nil {
					t.Fatalf("%s/%s PSS: %v", label, hashName, err)
				}
			}
			_, err := callNs(t, ns, "sign", named("RSA-PSS", fieldPair("saltLength", core.NumberValue(20))), idx, str("payload"))
			expectThrown(t, err, "NotSupportedError", "saltLength")
		}
	}

	// SHA-1 is refused for both RSA schemes.
	for _, name := range []string{"RSASSA-PKCS1-v1_5", "RSA-PSS"} {
		_, err := callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(der), named(name, hashField("SHA-1")))
		expectThrown(t, err, "NotSupportedError", "SHA-1")
	}

	// verify only works with HMAC keys.
	idx := importKey(t, ns, "pkcs8", core.BytesValue(der), named("RSASSA-PKCS1-v1_5", hashField("SHA-256")))
	_, err := callNs(t, ns, "verify", named("RSASSA-PKCS1-v1_5"), idx, str("sig"), str("payload"))
	expectThrown(t, err, "NotSupportedError", "HMAC")

	// An EC key is not an RSA key.
	ecDER := pkcs8DER(t, ecTestKey(t, elliptic.P256()))
	_, err = callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(ecDER), named("RSA-PSS", hashField("SHA-256")))
	expectThrown(t, err, "DataError", "RSA")
}

// verifyP1363 checks a fixed-width r||s signature against pub.
func verifyP1363(pub *ecdsa.PublicKey, digest, sig []byte) bool {
	half := len(sig) / 2
	r := new(big.Int).SetBytes(sig[:half])
	s := new(big.Int).SetBytes(sig[half:])
	return ecdsa.Verify(pub, digest, r, s)
}

func TestCryptoECDSA(t *testing.T) {
	ns := CryptoNamespace(NewMemorySecrets())
	curves := []struct {
		name   string
		curve  elliptic.Curve
		hash   string
		digest func([]byte) []byte
		width  int
	}{
		{"P-256", elliptic.P256(), "SHA-256", func(b []byte) []byte { s := sha256.Sum256(b); return s[:] }, 64},
		{"P-384", elliptic.P384(), "SHA-384", func(b []byte) []byte { s := sha512.Sum384(b); return s[:] }, 96},
	}
	for _, c := range curves {
		key := ecTestKey(t, c.curve)
		der := pkcs8DER(t, key)
		for label, material := range map[string]core.HostValue{
			"DER":            core.BytesValue(der),
			"PEM":            str(pemText("PRIVATE KEY", der)),
			"PEM after cert": str(leadingCertPEM + pemText("PRIVATE KEY", der)),
		} {
			// Signatures are fixed-width IEEE P1363 and verify with crypto/ecdsa.
			idx := importKey(t, ns, "pkcs8", material, named("ECDSA", fieldPair("namedCurve", str(c.name))))
			sig := signBytes(t, ns, named("ECDSA", hashField(c.hash)), idx, "payload")
			if len(sig) != c.width || !verifyP1363(&key.PublicKey, c.digest([]byte("payload")), sig) {
				t.Fatalf("%s/%s: signature (%d bytes) does not verify", c.name, label, len(sig))
			}
			if verifyP1363(&key.PublicKey, c.digest([]byte("other")), sig) {
				t.Fatalf("%s/%s: signature verifies for other data", c.name, label)
			}

			// Mismatched or missing hashes are refused at sign time.
			for _, h := range []string{"SHA-1", "SHA-512", map[string]string{"SHA-256": "SHA-384", "SHA-384": "SHA-256"}[c.hash]} {
				_, err := callNs(t, ns, "sign", named("ECDSA", hashField(h)), idx, str("payload"))
				expectThrown(t, err, "NotSupportedError", "ECDSA signs")
			}
			_, err := callNs(t, ns, "sign", named("ECDSA"), idx, str("payload"))
			expectThrown(t, err, "NotSupportedError", "")
		}
	}

	p256DER := pkcs8DER(t, ecTestKey(t, elliptic.P256()))
	p384DER := pkcs8DER(t, ecTestKey(t, elliptic.P384()))

	// Unsupported curves are NotSupportedError.
	for _, curve := range []string{"P-521", "secp256k1", ""} {
		_, err := callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(p256DER), named("ECDSA", fieldPair("namedCurve", str(curve))))
		expectThrown(t, err, "NotSupportedError", "curves")
	}

	// A key on a different curve than declared is a DataError.
	_, err := callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(p384DER), named("ECDSA", fieldPair("namedCurve", str("P-256"))))
	expectThrown(t, err, "DataError", "curve")
	_, err = callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(p256DER), named("ECDSA", fieldPair("namedCurve", str("P-384"))))
	expectThrown(t, err, "DataError", "curve")

	// An RSA key is not an ECDSA key.
	_, err = callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue(pkcs8DER(t, rsaTestKey(t))), named("ECDSA", fieldPair("namedCurve", str("P-256"))))
	expectThrown(t, err, "DataError", "")

	// SEC1 "EC PRIVATE KEY" PEM is rejected in favor of PKCS#8.
	sec1, err := x509.MarshalECPrivateKey(ecTestKey(t, elliptic.P256()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = callNs(t, ns, "importKey", str("pkcs8"), str(pemText("EC PRIVATE KEY", sec1)), named("ECDSA", fieldPair("namedCurve", str("P-256"))))
	expectThrown(t, err, "NotSupportedError", "SEC1")
}

func TestCryptoImportErrors(t *testing.T) {
	ns := CryptoNamespace(NewMemorySecrets())
	rsaAlg := named("RSASSA-PKCS1-v1_5", hashField("SHA-256"))
	ecAlg := named("ECDSA", fieldPair("namedCurve", str("P-256")))

	// Unsupported algorithm/format combinations are NotSupportedError.
	unsupported := []struct {
		format string
		alg    core.HostValue
	}{
		{"raw", named("AES-GCM")},
		{"pkcs8", named("HMAC", hashField("SHA-256"))},
		{"raw", rsaAlg},
		{"spki", ecAlg},
		{"jwk", named("HMAC", hashField("SHA-256"))},
		{"raw", core.Undefined()},
	}
	for _, u := range unsupported {
		_, err := callNs(t, ns, "importKey", str(u.format), str("material"), u.alg)
		expectThrown(t, err, "NotSupportedError", "importKey takes")
	}

	// Malformed PEM, base64, and DER are DataError for both RSA and ECDSA.
	bad := map[string]string{
		"no end marker":     "-----BEGIN PRIVATE KEY-----\nAAAA\n",
		"bad base64":        "-----BEGIN PRIVATE KEY-----\n!!!!\n-----END PRIVATE KEY-----\n",
		"bad padding":       "-----BEGIN PRIVATE KEY-----\nAAA\n-----END PRIVATE KEY-----\n",
		"empty body":        "-----BEGIN PRIVATE KEY-----\n-----END PRIVATE KEY-----\n",
		"only certificate":  leadingCertPEM,
		"lowercase label":   "-----BEGIN private key-----\nAAAA\n-----END private key-----\n",
		"unterminated hdr":  "-----BEGIN PRIVATE KEY",
		"invalid DER":       "definitely not DER",
		"valid b64 bad DER": "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n",
	}
	for name, material := range bad {
		for _, a := range []core.HostValue{rsaAlg, ecAlg} {
			_, err := callNs(t, ns, "importKey", str("pkcs8"), str(material), a)
			if err == nil {
				t.Fatalf("%s: expected DataError", name)
			}
			if kind, msg := thrownKind(t, err); kind != "DataError" {
				t.Fatalf("%s: got %s %q, want DataError", name, kind, msg)
			}
		}
	}
	_, err := callNs(t, ns, "importKey", str("pkcs8"), core.BytesValue([]byte{0x30, 0x03, 0xff, 0xfe}), rsaAlg)
	expectThrown(t, err, "DataError", "")

	// Non-bytes material is a TypeError.
	_, err = callNs(t, ns, "importKey", str("raw"), core.NumberValue(1), named("HMAC", hashField("SHA-256")))
	expectThrown(t, err, "TypeError", "key material")
}

func TestCryptoInvalidKeyIndex(t *testing.T) {
	// Handles are this namespace's random prefix followed by the key's canonical index.
	ns := CryptoNamespace(NewMemorySecrets())
	idx := importKey(t, ns, "raw", str("k"), named("HMAC", hashField("SHA-256")))
	prefix, ok := strings.CutSuffix(idx.Str, "0")
	if !ok || len(prefix) != 33 || !strings.HasSuffix(prefix, ":") {
		t.Fatalf("first key handle = %q, want <32 hex>:0", idx.Str)
	}
	if next := importKey(t, ns, "raw", str("k2"), named("HMAC", hashField("SHA-256"))); next.Str != prefix+"1" {
		t.Fatalf("second key handle = %q, want %q", next.Str, prefix+"1")
	}

	// Numbers, missing keys, foreign prefixes, and non-canonical suffixes are not handles.
	bads := []core.HostValue{core.NumberValue(0), core.NumberValue(-1), str("0"), core.Undefined(), str(prefix + "2"), str(prefix)}
	for _, suffix := range []string{"+0", "-0", "00", "01", " 0", "0 ", "0a", "99999999999999999999999"} {
		bads = append(bads, str(prefix+suffix))
	}
	for _, bad := range bads {
		_, err := callNs(t, ns, "sign", str("HMAC"), bad, str("data"))
		expectThrown(t, err, "InvalidAccessError", "importKey")
		_, err = callNs(t, ns, "verify", str("HMAC"), bad, str("sig"), str("data"))
		expectThrown(t, err, "InvalidAccessError", "importKey")
	}

	// Keys are per-namespace: another namespace, as after a restore, rejects this one's handle.
	_, err := callNs(t, CryptoNamespace(NewMemorySecrets()), "sign", str("HMAC"), idx, str("data"))
	expectThrown(t, err, "InvalidAccessError", "")

	// Non-bytes data and signatures are TypeErrors.
	_, err = callNs(t, ns, "sign", str("HMAC"), idx, core.NumberValue(1))
	expectThrown(t, err, "TypeError", "the data to sign")
	_, err = callNs(t, ns, "verify", str("HMAC"), idx, core.NumberValue(1), str("d"))
	expectThrown(t, err, "TypeError", "the signature")
	_, err = callNs(t, ns, "verify", str("HMAC"), idx, str("s"), core.NumberValue(1))
	expectThrown(t, err, "TypeError", "the signed data")
}

func TestCryptoRandomSecret(t *testing.T) {
	secrets := NewMemorySecrets()
	ns := CryptoNamespace(secrets)

	cases := []struct {
		length   int
		alphabet string
	}{
		{1, "ab"},
		{64, "01"},
		{200, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"},
		{50, "αβγδ€"},
		{maxSecretLength, "xyz"},
	}
	for _, tc := range cases {
		v, err := callNs(t, ns, "randomSecret", core.NumberValue(float64(tc.length)), str(tc.alphabet))
		if err != nil || !strings.HasPrefix(v.Str, "__secret_") {
			t.Fatalf("randomSecret(%d, %q) = %+v, %v", tc.length, tc.alphabet, v, err)
		}
		rev, err := secrets.Reveal([]byte(v.Str))
		if err != nil {
			t.Fatal(err)
		}
		if n := utf8.RuneCount(rev.Bytes); n != tc.length {
			t.Fatalf("randomSecret(%d) revealed %d runes", tc.length, n)
		}
		for _, r := range string(rev.Bytes) {
			if !strings.ContainsRune(tc.alphabet, r) {
				t.Fatalf("rune %q outside alphabet %q", r, tc.alphabet)
			}
		}
	}

	// Lengths outside 1..maxSecretLength are TypeErrors.
	for _, n := range []core.HostValue{core.NumberValue(0), core.NumberValue(-1), core.NumberValue(maxSecretLength + 1), core.NumberValue(math.NaN()), core.Undefined()} {
		_, err := callNs(t, ns, "randomSecret", n, str("ab"))
		expectThrown(t, err, "TypeError", "randomSecret makes")
	}

	// Alphabets outside 2..256 runes are TypeErrors.
	big := strings.Repeat("a", 257)
	for _, a := range []core.HostValue{str(""), str("a"), str("€"), str(big), core.NumberValue(5), core.Undefined()} {
		_, err := callNs(t, ns, "randomSecret", core.NumberValue(8), a)
		expectThrown(t, err, "TypeError", "alphabet")
	}
	exactly256 := make([]rune, 256)
	for i := range exactly256 {
		exactly256[i] = rune(0x100 + i)
	}
	if _, err := callNs(t, ns, "randomSecret", core.NumberValue(8), str(string(exactly256))); err != nil {
		t.Fatalf("256-rune alphabet: %v", err)
	}
}

func TestRandomTextUsesWholeAlphabet(t *testing.T) {
	// With 4096 draws from a 4-letter alphabet every letter appears.
	out, err := randomText(4096, []rune("wxyz"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range "wxyz" {
		if !strings.ContainsRune(string(out), r) {
			t.Fatalf("letter %q never drawn", r)
		}
	}
}

func TestCryptoImportKeyCap(t *testing.T) {
	// A namespace imports at most maxImportedKeys keys; earlier keys still sign afterwards.
	ns := CryptoNamespace(NewMemorySecrets())
	alg := named("HMAC", hashField("SHA-256"))
	first := importKey(t, ns, "raw", str("k"), alg)
	for range maxImportedKeys - 1 {
		importKey(t, ns, "raw", str("k"), alg)
	}
	_, err := callNs(t, ns, "importKey", str("raw"), str("k"), alg)
	expectThrown(t, err, "QuotaExceededError", "at most 4096 keys")
	if sig := signBytes(t, ns, named("HMAC"), first, "data"); len(sig) != 32 {
		t.Fatalf("sign after cap = %d bytes, want 32", len(sig))
	}
}

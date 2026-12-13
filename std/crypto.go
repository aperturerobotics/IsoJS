package std

import (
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
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"hash"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/core"
)

const (
	// maxRandomBytes caps one random() call, matching Web Crypto getRandomValues.
	maxRandomBytes = 65_536
	// maxSecretLength caps the length of a generated randomSecret.
	maxSecretLength = 4_096
)

type hashKind uint8

const (
	hashSHA1 hashKind = iota
	hashSHA256
	hashSHA384
	hashSHA512
)

func parseHash(name string) (hashKind, bool) {
	switch strings.ToUpper(name) {
	case "SHA-1":
		return hashSHA1, true
	case "SHA-256":
		return hashSHA256, true
	case "SHA-384":
		return hashSHA384, true
	case "SHA-512":
		return hashSHA512, true
	default:
		return 0, false
	}
}

func (h hashKind) cryptoHash() crypto.Hash {
	switch h {
	case hashSHA1:
		return crypto.SHA1
	case hashSHA256:
		return crypto.SHA256
	case hashSHA384:
		return crypto.SHA384
	case hashSHA512:
		return crypto.SHA512
	default:
		return crypto.SHA256
	}
}

func (h hashKind) newHash() hash.Hash {
	switch h {
	case hashSHA1:
		return sha1.New()
	case hashSHA256:
		return sha256.New()
	case hashSHA384:
		return sha512.New384()
	case hashSHA512:
		return sha512.New()
	default:
		return sha256.New()
	}
}

func (h hashKind) sum(data []byte) []byte {
	hasher := h.newHash()
	_, _ = hasher.Write(data)
	return hasher.Sum(nil)
}

type curveKind uint8

const (
	curveP256 curveKind = iota
	curveP384
)

func (c curveKind) ellipticCurve() elliptic.Curve {
	if c == curveP384 {
		return elliptic.P384()
	}
	return elliptic.P256()
}

func (c curveKind) coordBytes() int {
	if c == curveP384 {
		return 48
	}
	return 32
}

type keyKind uint8

const (
	keyHMAC keyKind = iota
	keyRSA
	keyECDSA
)

type importedKey struct {
	kind       keyKind
	hash       hashKind
	hmacSecret []byte
	rsaKey     *rsa.PrivateKey
	rsaPSS     bool
	ecdsaKey   *ecdsa.PrivateKey
	curve      curveKind
}

func notSupportedError(msg string) error {
	return thrownError("NotSupportedError", msg)
}

func dataError(msg string) error {
	return thrownError("DataError", msg)
}

func hashOf(algorithm *core.HostValue) (hashKind, error) {
	name, ok := textFrom(algorithm)
	if !ok {
		name, ok = textFrom(fieldOf(algorithm, "name"))
	}
	if ok {
		if h, valid := parseHash(name); valid {
			return h, nil
		}
	}
	return 0, notSupportedError("the hashes are SHA-1, SHA-256, SHA-384 and SHA-512")
}

func nameOf(algorithm *core.HostValue) string {
	name, ok := textFrom(algorithm)
	if !ok {
		name, _ = textFrom(fieldOf(algorithm, "name"))
	}
	return strings.ToUpper(name)
}

func isValidPEMLabel(label string) bool {
	if label == "" {
		return false
	}
	for i := 0; i < len(label); i++ {
		b := label[i]
		isUpper := b >= 'A' && b <= 'Z'
		isDigit := b >= '0' && b <= '9'
		if !isUpper && !isDigit && b != ' ' {
			return false
		}
	}
	return true
}

// pemPrivateKey finds the first private-key PEM block in material, skipping non-key blocks.
func pemPrivateKey(material []byte) (string, string, error) {
	if !utf8.Valid(material) {
		return "", "", dataError("the PEM text holds no private key")
	}
	cursor := string(material)
	for {
		_, afterBegin, found := strings.Cut(cursor, "-----BEGIN ")
		if !found {
			return "", "", dataError("the PEM text holds no private key")
		}
		rawLabel, afterHeader, ok := strings.Cut(afterBegin, "-----")
		if !ok {
			return "", "", dataError("the PEM text holds no private key")
		}
		label := strings.TrimSpace(rawLabel)
		if !isValidPEMLabel(label) {
			return "", "", dataError("the PEM text holds no private key")
		}
		endMarker := fmt.Sprintf("-----END %s-----", label)
		body, tail, ok := strings.Cut(afterHeader, endMarker)
		if !ok {
			return "", "", dataError("the PEM text holds no private key")
		}
		if label == "PRIVATE KEY" || label == "RSA PRIVATE KEY" || label == "EC PRIVATE KEY" {
			return label, body, nil
		}
		cursor = tail
	}
}

func decodePEMBase64(body string) ([]byte, bool) {
	// Strip ASCII whitespace and decode with strict standard base64 padding.
	compact := make([]byte, 0, len(body))
	for i := 0; i < len(body); i++ {
		b := body[i]
		if b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' {
			continue
		}
		compact = append(compact, b)
	}
	if len(compact) == 0 || len(compact)%4 != 0 {
		return nil, false
	}
	decoded, err := base64.StdEncoding.DecodeString(string(compact))
	if err != nil {
		return nil, false
	}
	return decoded, true
}

// extractDER returns raw DER bytes from DER or PEM input, rejecting SEC1 EC PEM blocks by name.
func extractDER(material []byte) ([]byte, error) {
	if !utf8.Valid(material) || !strings.Contains(string(material), "-----BEGIN ") {
		out := make([]byte, len(material))
		copy(out, material)
		return out, nil
	}
	label, body, err := pemPrivateKey(material)
	if err != nil {
		return nil, err
	}
	switch label {
	case "EC PRIVATE KEY":
		return nil, notSupportedError("EC keys must be in PKCS#8 format (BEGIN PRIVATE KEY), not SEC1 (BEGIN EC PRIVATE KEY)")
	case "PRIVATE KEY", "RSA PRIVATE KEY":
		derBytes, ok := decodePEMBase64(body)
		if !ok {
			return nil, dataError("the PEM text holds no private key")
		}
		return derBytes, nil
	default:
		return nil, dataError("the PEM text holds no private key")
	}
}

func parseRSAPrivateKey(derBytes []byte) (*rsa.PrivateKey, error) {
	// Try PKCS#8 first, then fall back to PKCS#1.
	if parsed, err := x509.ParsePKCS8PrivateKey(derBytes); err == nil {
		if rsaKey, ok := parsed.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(derBytes); err == nil {
		return rsaKey, nil
	}
	return nil, dataError("not an RSA private key")
}

func parseECDSAPrivateKey(derBytes []byte, curve curveKind) (*ecdsa.PrivateKey, error) {
	// Verify the PKCS#8 key is ECDSA and matches the declared named curve.
	parsed, err := x509.ParsePKCS8PrivateKey(derBytes)
	if err != nil {
		return nil, dataError(fmt.Sprintf("not an ECDSA private key for the curve: %v", err))
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || ecKey.Curve != curve.ellipticCurve() {
		return nil, dataError("not an ECDSA private key for the curve")
	}
	return ecKey, nil
}

func importCryptoKey(algorithm *core.HostValue, format string, material []byte) (importedKey, error) {
	name := nameOf(algorithm)
	switch {
	case name == "HMAC" && format == "raw":
		h, err := hashOf(fieldOf(algorithm, "hash"))
		if err != nil {
			return importedKey{}, err
		}
		secretCopy := make([]byte, len(material))
		copy(secretCopy, material)
		return importedKey{kind: keyHMAC, hash: h, hmacSecret: secretCopy}, nil

	case (name == "RSASSA-PKCS1-V1_5" || name == "RSA-PSS") && format == "pkcs8":
		h, err := hashOf(fieldOf(algorithm, "hash"))
		if err != nil {
			return importedKey{}, err
		}
		if h == hashSHA1 {
			return importedKey{}, notSupportedError("RSA signing with SHA-1 is not supported")
		}
		derBytes, err := extractDER(material)
		if err != nil {
			return importedKey{}, err
		}
		defer zeroBytes(derBytes)
		rsaKey, err := parseRSAPrivateKey(derBytes)
		if err != nil {
			return importedKey{}, err
		}
		return importedKey{kind: keyRSA, hash: h, rsaKey: rsaKey, rsaPSS: name == "RSA-PSS"}, nil

	case name == "ECDSA" && format == "pkcs8":
		curveName, _ := textFrom(fieldOf(algorithm, "namedCurve"))
		var curve curveKind
		switch curveName {
		case "P-256":
			curve = curveP256
		case "P-384":
			curve = curveP384
		default:
			return importedKey{}, notSupportedError("the curves are P-256 and P-384")
		}
		derBytes, err := extractDER(material)
		if err != nil {
			return importedKey{}, err
		}
		defer zeroBytes(derBytes)
		ecKey, err := parseECDSAPrivateKey(derBytes, curve)
		if err != nil {
			return importedKey{}, err
		}
		return importedKey{kind: keyECDSA, ecdsaKey: ecKey, curve: curve}, nil

	default:
		return importedKey{}, notSupportedError(fmt.Sprintf(
			"importKey takes HMAC as raw, and RSASSA-PKCS1-v1_5, RSA-PSS and ECDSA as pkcs8, not %s as %s",
			name, format,
		))
	}
}

func signWithKey(key *importedKey, algorithm *core.HostValue, data []byte) ([]byte, error) {
	opErr := func() error { return thrownError("OperationError", "the signature could not be made") }

	switch key.kind {
	case keyHMAC:
		mac := hmac.New(key.hash.newHash, key.hmacSecret)
		_, _ = mac.Write(data)
		return mac.Sum(nil), nil

	case keyRSA:
		digest := key.hash.sum(data)
		ch := key.hash.cryptoHash()
		if key.rsaPSS {
			if salt, ok := numberFrom(fieldOf(algorithm, "saltLength")); ok && int(salt) != len(digest) {
				return nil, notSupportedError("RSA-PSS signs with a salt as long as the hash: leave saltLength out, or set it to that")
			}
			sig, err := rsa.SignPSS(rand.Reader, key.rsaKey, ch, digest, &rsa.PSSOptions{
				SaltLength: rsa.PSSSaltLengthEqualsHash,
				Hash:       ch,
			})
			if err != nil {
				return nil, opErr()
			}
			return sig, nil
		}
		sig, err := rsa.SignPKCS1v15(rand.Reader, key.rsaKey, ch, digest)
		if err != nil {
			return nil, opErr()
		}
		return sig, nil

	case keyECDSA:
		h, err := hashOf(fieldOf(algorithm, "hash"))
		if err != nil {
			return nil, err
		}
		validPair := (key.curve == curveP256 && h == hashSHA256) || (key.curve == curveP384 && h == hashSHA384)
		if !validPair {
			return nil, notSupportedError("ECDSA signs P-256 with SHA-256 and P-384 with SHA-384")
		}
		digest := h.sum(data)
		r, s, err := ecdsa.Sign(rand.Reader, key.ecdsaKey, digest)
		if err != nil {
			return nil, opErr()
		}
		// Encode as fixed-width IEEE P1363 (r || s) to match Web Crypto.
		size := key.curve.coordBytes()
		out := make([]byte, 2*size)
		r.FillBytes(out[:size])
		s.FillBytes(out[size:])
		return out, nil

	default:
		return nil, opErr()
	}
}

func randomBytes(length int) ([]byte, error) {
	out := make([]byte, length)
	if _, err := rand.Read(out); err != nil {
		return nil, thrownError("OperationError", "the system has no random bytes to give")
	}
	return out, nil
}

// randomText draws length runes uniformly from alphabet using rejection sampling.
func randomText(length int, alphabet []rune) ([]byte, error) {
	// Keep random bytes below the largest multiple of the alphabet size, so each
	// rune is equally likely, until the text is full.
	count := len(alphabet)
	fair := 256 - (256 % count)
	out := make([]byte, 0, length)
	filled := 0
	for filled < length {
		chunk, err := randomBytes(64)
		if err != nil {
			zeroBytes(out)
			return nil, err
		}
		for _, b := range chunk {
			if int(b) < fair && filled < length {
				out = utf8.AppendRune(out, alphabet[int(b)%count])
				filled++
			}
		}
	}
	return out, nil
}

// maxImportedKeys is the most keys one namespace (one run or session) may import; keys stay in host memory
// outside the VM heap limit until the namespace is dropped.
const maxImportedKeys = 4096

// keyHandlePrefix returns a random 128-bit hex prefix, ending in ':', for a namespace's key handles, so a key
// handle carried across a suspend/resume or session restore never aliases a key imported afterwards. It returns
// "" when the system has no random bytes, so importKey fails closed instead of using a predictable prefix.
func keyHandlePrefix() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:]) + ":"
}

// keyHandleIndex parses a key handle importKey returned under prefix into its index. Only the canonical decimal
// form is accepted, so "+0", "00", or " 0" cannot forge a handle to key 0.
func keyHandleIndex(v *core.HostValue, prefix string) (int, bool) {
	// Strip this namespace's prefix from a string handle.
	text, ok := textFrom(v)
	if !ok || prefix == "" {
		return 0, false
	}
	rest, ok := strings.CutPrefix(text, prefix)
	if !ok || rest == "" || (len(rest) > 1 && rest[0] == '0') {
		return 0, false
	}

	// Accept only ASCII digits that fit an int.
	for i := range len(rest) {
		if rest[i] < '0' || rest[i] > '9' {
			return 0, false
		}
	}
	idx, err := strconv.Atoi(rest)
	return idx, err == nil
}

// CryptoNamespace constructs the host "crypto" namespace with random, uuid, digest,
// importKey, sign, verify, and randomSecret. importKey returns an opaque handle that only
// this namespace accepts, and imports at most maxImportedKeys keys.
func CryptoNamespace(secrets Secrets) core.HostValue {
	// Hold this namespace's imported keys and the random prefix of their handles.
	var keysMu sync.Mutex
	var keys []importedKey
	prefix := keyHandlePrefix()

	// lookupKey copies the key a handle names, or fails with InvalidAccessError.
	lookupKey := func(handle *core.HostValue) (*importedKey, error) {
		// Resolve the handle under the lock and copy the key out.
		keysMu.Lock()
		defer keysMu.Unlock()
		idx, ok := keyHandleIndex(handle, prefix)
		if !ok || idx >= len(keys) {
			return nil, thrownError("InvalidAccessError",
				"the key is not one importKey returned in this run; import it again after a resume or restore")
		}
		k := keys[idx]
		return &k, nil
	}

	// Make a function that reveals an argument to its bytes.
	revealArg := func(v *core.HostValue, what string) ([]byte, error) {
		// Read the argument's bytes, then reveal them through the secret store.
		given, ok := bytesFrom(v)
		if !ok {
			return nil, typeError(fmt.Sprintf("%s is a string, an ArrayBuffer or a view of one", what))
		}
		revealed, err := secrets.Reveal(given)
		if err != nil {
			return nil, typeError(err.Error())
		}
		return revealed.Bytes, nil
	}

	// Make random(n), which returns n random bytes.
	randomFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Clamp the length, refuse one past the limit, then draw the bytes. The
		// limit is checked in float64 so a huge length is never converted to int.
		n, _ := numberFrom(argAt(args, 0))
		n = math.Trunc(max(n, 0))
		if n > maxRandomBytes {
			return core.Undefined(), thrownError("QuotaExceededError", fmt.Sprintf(
				"getRandomValues fills at most %d bytes at a time", maxRandomBytes,
			))
		}
		b, err := randomBytes(int(n))
		if err != nil {
			return core.Undefined(), err
		}
		return core.BytesValue(b), nil
	})

	// Make uuid(), which returns a random version 4 UUID.
	uuidFn := core.NewSyncHostFunction(func(_ []core.HostValue) (core.HostValue, error) {
		// Draw 16 random bytes.
		b, err := randomBytes(16)
		if err != nil {
			return core.Undefined(), err
		}

		// Version 4, variant 1 (RFC 9562).
		b[6] = (b[6] & 0x0f) | 0x40
		b[8] = (b[8] & 0x3f) | 0x80
		h := hex.EncodeToString(b)
		return core.StringValue(fmt.Sprintf("%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32])), nil
	})

	// Make digest(hash, data), which returns the hash of the revealed data.
	digestFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Pick the hash, reveal the data and hash it, clearing the data
		// afterwards.
		h, err := hashOf(argAt(args, 0))
		if err != nil {
			return core.Undefined(), err
		}
		data, err := revealArg(argAt(args, 1), "the data to digest")
		if err != nil {
			return core.Undefined(), err
		}
		defer zeroBytes(data)
		return core.BytesValue(h.sum(data)), nil
	})

	// importKey imports a key from revealed material and returns its opaque handle.
	importKeyFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Fail closed without a handle prefix, and refuse past the key cap before revealing any material.
		if prefix == "" {
			return core.Undefined(), thrownError("OperationError", "the system has no random bytes to give")
		}
		keysMu.Lock()
		full := len(keys) >= maxImportedKeys
		keysMu.Unlock()
		if full {
			return core.Undefined(), thrownError("QuotaExceededError",
				fmt.Sprintf("at most %d keys may be imported in one run", maxImportedKeys))
		}

		// Reveal the material and import the key.
		format, _ := textFrom(argAt(args, 0))
		material, err := revealArg(argAt(args, 1), "key material")
		if err != nil {
			return core.Undefined(), err
		}
		defer zeroBytes(material)
		key, err := importCryptoKey(argAt(args, 2), format, material)
		if err != nil {
			return core.Undefined(), err
		}

		// Store the key, rechecking the cap a concurrent import may have reached, and return its handle.
		keysMu.Lock()
		defer keysMu.Unlock()
		if len(keys) >= maxImportedKeys {
			return core.Undefined(), thrownError("QuotaExceededError",
				fmt.Sprintf("at most %d keys may be imported in one run", maxImportedKeys))
		}
		keys = append(keys, key)
		return core.StringValue(prefix + strconv.Itoa(len(keys)-1)), nil
	})

	// sign signs revealed data with the key a handle names.
	signFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Reveal the data to sign.
		algorithm := argAt(args, 0)
		data, err := revealArg(argAt(args, 2), "the data to sign")
		if err != nil {
			return core.Undefined(), err
		}
		defer zeroBytes(data)

		// Resolve the key handle.
		keyCopy, err := lookupKey(argAt(args, 1))
		if err != nil {
			return core.Undefined(), err
		}

		// Sign, sealing the signature when asked.
		sig, err := signWithKey(keyCopy, algorithm, data)
		if err != nil {
			return core.Undefined(), err
		}
		if flagFrom(fieldOf(algorithm, "seal")) {
			handle := secrets.Seal(sig)
			zeroBytes(sig)
			return core.StringValue(handle), nil
		}
		return core.BytesValue(sig), nil
	})

	// verify checks an HMAC signature with the key a handle names.
	verifyFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Reveal the signature and the signed data.
		given, err := revealArg(argAt(args, 2), "the signature")
		if err != nil {
			return core.Undefined(), err
		}
		defer zeroBytes(given)
		data, err := revealArg(argAt(args, 3), "the signed data")
		if err != nil {
			return core.Undefined(), err
		}
		defer zeroBytes(data)

		// Resolve an HMAC key and compare the signature in constant time.
		keyCopy, err := lookupKey(argAt(args, 1))
		if err != nil {
			return core.Undefined(), err
		}
		if keyCopy.kind != keyHMAC {
			return core.Undefined(), notSupportedError("verify works with HMAC keys")
		}
		mac := hmac.New(keyCopy.hash.newHash, keyCopy.hmacSecret)
		_, _ = mac.Write(data)
		return core.BoolValue(hmac.Equal(mac.Sum(nil), given)), nil
	})

	// Make randomSecret(length, alphabet), which seals a random text and returns
	// its handle.
	randomSecretFn := core.NewSyncHostFunction(func(args []core.HostValue) (core.HostValue, error) {
		// Read the length and check that it is in range.
		length, _ := numberFrom(argAt(args, 0))
		if length < 1 || length > maxSecretLength {
			return core.Undefined(), typeError(fmt.Sprintf("randomSecret makes 1 to %d characters", maxSecretLength))
		}

		// Read the alphabet and check its size.
		alphaText, _ := textFrom(argAt(args, 1))
		alphabet := []rune(alphaText)
		if len(alphabet) < 2 || len(alphabet) > 256 {
			return core.Undefined(), typeError("the alphabet of randomSecret has 2 to 256 characters")
		}

		// Draw the text, seal it and return its handle.
		made, err := randomText(int(length), alphabet)
		if err != nil {
			return core.Undefined(), err
		}
		handle := secrets.Seal(made)
		zeroBytes(made)
		return core.StringValue(handle), nil
	})

	return objectOf(
		fieldPair("random", core.FuncValue(randomFn)),
		fieldPair("uuid", core.FuncValue(uuidFn)),
		fieldPair("digest", core.FuncValue(digestFn)),
		fieldPair("importKey", core.FuncValue(importKeyFn)),
		fieldPair("sign", core.FuncValue(signFn)),
		fieldPair("verify", core.FuncValue(verifyFn)),
		fieldPair("randomSecret", core.FuncValue(randomSecretFn)),
	)
}

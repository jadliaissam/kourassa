// Package keyring seals AI provider keys at rest (M9 decision 2,
// docs/specs/ai.md): AES-256-GCM under a versioned set of 32-byte master
// keys from AI_KEYRING. The highest version seals; any listed version opens,
// so a new master key can be added, the rows re-sealed (`kourassa ai-rekey`)
// and the old version removed afterwards.
//
// Errors never carry key material, ciphertext or the additional data.
package keyring

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// MaxVersion bounds a version number (the database checks the same range).
const MaxVersion = 1000

// NonceSize is the GCM nonce length stored beside each ciphertext.
const NonceSize = 12

var (
	// ErrUnknownVersion: the row was sealed with a version not in the keyring.
	ErrUnknownVersion = errors.New("keyring: unknown key version")
	// ErrOpen: the ciphertext, nonce or additional data does not match.
	ErrOpen = errors.New("keyring: cannot open")
)

// Keyring holds the master keys by version. The zero value is unusable; a
// nil *Keyring means AI is not set up.
type Keyring struct {
	aeads   map[int]cipher.AEAD
	current int
}

// Parse reads "1:<base64>,2:<base64>": each entry a version (1..MaxVersion)
// and a standard or URL-safe base64 32-byte key. An empty string returns
// nil, nil (AI off). Messages name the entry's position, never its value.
func Parse(s string) (*Keyring, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	k := &Keyring{aeads: map[int]cipher.AEAD{}}
	seen := map[string]bool{}
	for i, part := range strings.Split(s, ",") {
		v, b64, ok := strings.Cut(strings.TrimSpace(part), ":")
		if !ok {
			return nil, fmt.Errorf("entry %d: want <version>:<base64 key>", i+1)
		}
		ver, err := strconv.Atoi(v)
		if err != nil || ver < 1 || ver > MaxVersion {
			return nil, fmt.Errorf("entry %d: version must be 1..%d", i+1, MaxVersion)
		}
		if _, dup := k.aeads[ver]; dup {
			return nil, fmt.Errorf("entry %d: version %d listed twice", i+1, ver)
		}
		raw, err := decode(b64)
		if err != nil || len(raw) != 32 {
			return nil, fmt.Errorf("entry %d: the key must be 32 bytes in base64", i+1)
		}
		if seen[string(raw)] {
			return nil, fmt.Errorf("entry %d: the same key is listed twice", i+1)
		}
		seen[string(raw)] = true
		block, err := aes.NewCipher(raw)
		if err != nil {
			return nil, fmt.Errorf("entry %d: %w", i+1, err)
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("entry %d: %w", i+1, err)
		}
		k.aeads[ver] = aead
		k.current = max(k.current, ver)
	}
	return k, nil
}

func decode(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("not base64")
}

// Current is the version new seals use.
func (k *Keyring) Current() int { return k.current }

// Has reports whether version can be opened.
func (k *Keyring) Has(version int) bool {
	_, ok := k.aeads[version]
	return ok
}

// Sealed is one sealed secret as stored.
type Sealed struct {
	Version    int
	Nonce      []byte
	Ciphertext []byte
}

// Seal encrypts plain under the current version with a fresh random nonce,
// binding it to aad.
func (k *Keyring) Seal(plain, aad []byte) (Sealed, error) {
	nonce := make([]byte, NonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	aead := k.aeads[k.current]
	return Sealed{Version: k.current, Nonce: nonce, Ciphertext: aead.Seal(nil, nonce, plain, aad)}, nil
}

// Open decrypts s, which must have been sealed with the same aad.
func (k *Keyring) Open(s Sealed, aad []byte) ([]byte, error) {
	aead, ok := k.aeads[s.Version]
	if !ok {
		return nil, ErrUnknownVersion
	}
	if len(s.Nonce) != NonceSize {
		return nil, ErrOpen
	}
	plain, err := aead.Open(nil, s.Nonce, s.Ciphertext, aad)
	if err != nil {
		return nil, ErrOpen
	}
	return plain, nil
}

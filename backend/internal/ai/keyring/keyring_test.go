package keyring

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func key(b byte) string { return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32)) }

func TestParse(t *testing.T) {
	k, err := Parse("")
	if k != nil || err != nil {
		t.Fatalf("empty: %v %v", k, err)
	}
	k, err = Parse(" 1:" + key(1) + ", 3:" + key(3) + " ")
	if err != nil {
		t.Fatal(err)
	}
	if k.Current() != 3 || !k.Has(1) || k.Has(2) {
		t.Fatalf("current %d", k.Current())
	}
	secret := key(9)
	for _, bad := range []string{
		"x", "0:" + key(1), "1001:" + key(1), "a:" + key(1),
		"1:" + base64.StdEncoding.EncodeToString([]byte("short")),
		"1:" + key(1) + ",1:" + key(2),
		"1:" + key(1) + ",2:" + key(1),
		"1:" + secret + ",2:%%%",
	} {
		_, err := Parse(bad)
		if err == nil {
			t.Fatalf("%q accepted", bad)
		}
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error echoes the key: %v", err)
		}
	}
}

func TestSealOpen(t *testing.T) {
	k, _ := Parse("1:" + key(1))
	aad := []byte("ai_key|professor|row-1|owner-1|openai")
	s, err := k.Seal([]byte("sk-secret"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != 1 || len(s.Nonce) != NonceSize || bytes.Contains(s.Ciphertext, []byte("sk-secret")) {
		t.Fatalf("sealed %+v", s)
	}
	got, err := k.Open(s, aad)
	if err != nil || string(got) != "sk-secret" {
		t.Fatalf("open: %q %v", got, err)
	}
	// Another row's or owner's additional data: refused.
	if _, err := k.Open(s, []byte("ai_key|professor|row-2|owner-1|openai")); !errors.Is(err, ErrOpen) {
		t.Fatalf("swapped aad: %v", err)
	}
	// Fresh nonce per seal.
	s2, _ := k.Seal([]byte("sk-secret"), aad)
	if bytes.Equal(s.Nonce, s2.Nonce) || bytes.Equal(s.Ciphertext, s2.Ciphertext) {
		t.Fatal("nonce reused")
	}
	// Tampered ciphertext or nonce.
	bad := s
	bad.Ciphertext = append([]byte{}, s.Ciphertext...)
	bad.Ciphertext[0] ^= 1
	if _, err := k.Open(bad, aad); !errors.Is(err, ErrOpen) {
		t.Fatalf("tampered: %v", err)
	}
	bad = s
	bad.Nonce = s.Nonce[:5]
	if _, err := k.Open(bad, aad); !errors.Is(err, ErrOpen) {
		t.Fatalf("short nonce: %v", err)
	}
}

func TestRotation(t *testing.T) {
	old, _ := Parse("1:" + key(1))
	aad := []byte("aad")
	s, _ := old.Seal([]byte("k"), aad)
	both, _ := Parse("1:" + key(1) + ",2:" + key(2))
	if got, err := both.Open(s, aad); err != nil || string(got) != "k" {
		t.Fatalf("old version with both: %v", err)
	}
	s2, _ := both.Seal([]byte("k"), aad)
	if s2.Version != 2 {
		t.Fatalf("seals with %d", s2.Version)
	}
	onlyNew, _ := Parse("2:" + key(2))
	if _, err := onlyNew.Open(s, aad); !errors.Is(err, ErrUnknownVersion) {
		t.Fatalf("removed version: %v", err)
	}
	// Same version number, different key: cannot open.
	other, _ := Parse("1:" + key(7))
	if _, err := other.Open(s, aad); !errors.Is(err, ErrOpen) {
		t.Fatalf("wrong key: %v", err)
	}
}

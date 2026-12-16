package cryptoutil

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := DeriveKey("test-config-encryption-key")
	plaintext := "sk-live-super-secret-api-key-1234567890"

	enc, err := EncryptString(key, plaintext)
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	if enc == plaintext || strings.Contains(enc, plaintext) {
		t.Fatal("ciphertext must not contain the plaintext")
	}
	dec, err := DecryptString(key, enc)
	if err != nil {
		t.Fatalf("DecryptString: %v", err)
	}
	if dec != plaintext {
		t.Errorf("decrypted = %q, want %q", dec, plaintext)
	}
}

func TestEncryptUsesRandomNonce(t *testing.T) {
	key := DeriveKey("secret")
	plain := "same-plaintext-value"

	first, err := EncryptString(key, plain)
	if err != nil {
		t.Fatalf("first encrypt: %v", err)
	}
	second, err := EncryptString(key, plain)
	if err != nil {
		t.Fatalf("second encrypt: %v", err)
	}
	if first == second {
		t.Fatal("two encryptions of the same plaintext must differ (random nonce)")
	}
	for _, ct := range []string{first, second} {
		got, err := DecryptString(key, ct)
		if err != nil || got != plain {
			t.Fatalf("roundtrip failed for %q: got %q, err %v", ct, got, err)
		}
	}
}

func TestCiphertextLayout(t *testing.T) {
	key := DeriveKey("layout-key")
	plain := []byte("abcdef")
	enc, err := Encrypt(key, plain)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		t.Fatalf("ciphertext is not std base64: %v", err)
	}
	// nonce (12) + plaintext (6) + GCM tag (16)
	if len(raw) != NonceSize+len(plain)+16 {
		t.Errorf("raw ciphertext length = %d, want %d", len(raw), NonceSize+len(plain)+16)
	}
}

func TestEncryptEmptyPlaintext(t *testing.T) {
	key := DeriveKey("k")
	enc, err := EncryptString(key, "")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	dec, err := DecryptString(key, enc)
	if err != nil || dec != "" {
		t.Fatalf("roundtrip empty failed: %q, %v", dec, err)
	}
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	key := DeriveKey("k")
	enc, err := EncryptString(key, "secret")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	raw, _ := base64.StdEncoding.DecodeString(enc)
	raw[len(raw)-1] ^= 0xff
	tampered := base64.StdEncoding.EncodeToString(raw)
	if _, err := DecryptString(key, tampered); err == nil {
		t.Fatal("expected tampered ciphertext to fail authentication")
	}
}

func TestDecryptWrongKeyFails(t *testing.T) {
	enc, err := EncryptString(DeriveKey("key-one"), "secret")
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	if _, err := DecryptString(DeriveKey("key-two"), enc); err == nil {
		t.Fatal("expected decryption with a different key to fail")
	}
}

func TestDecryptRejectsMalformedInput(t *testing.T) {
	key := DeriveKey("k")
	cases := map[string]string{
		"not base64":     "!!!not-base64!!!",
		"too short":      base64.StdEncoding.EncodeToString([]byte("short")),
		"valid b64 junk": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 40)),
		"empty":          "",
	}
	for name, input := range cases {
		if _, err := Decrypt(key, input); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestEncryptRejectsBadKeyLength(t *testing.T) {
	if _, err := Encrypt([]byte("short-key"), []byte("x")); err == nil {
		t.Fatal("expected error for non-32-byte key")
	}
}

func TestMaskSecret(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"sk-1234567890abcdef", "sk-1****cdef"},
		{"12345678", "1234****5678"},
		{"1234567", "****"},
		{"", "****"},
		{"abc", "****"},
		{"sk-1234", "****"},
		{"sk-12345", "sk-1****2345"},
		{"secret-key-with-unicode-密码密码", "secr****密码密码"},
	}
	for _, tc := range cases {
		if got := MaskSecret(tc.in); got != tc.want {
			t.Errorf("MaskSecret(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDeriveKeyIs32BytesAndDeterministic(t *testing.T) {
	k1 := DeriveKey("abc")
	k2 := DeriveKey("abc")
	if len(k1) != 32 {
		t.Fatalf("len(DeriveKey) = %d, want 32", len(k1))
	}
	if !bytes.Equal(k1, k2) {
		t.Fatal("DeriveKey must be deterministic")
	}
	if bytes.Equal(k1, DeriveKey("abd")) {
		t.Fatal("different secrets must derive different keys")
	}
}

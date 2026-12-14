package secret

import (
	"bytes"
	"testing"
)

func testKey(t *testing.T, fill byte) []byte {
	t.Helper()
	key := bytes.Repeat([]byte{fill}, KeySize)
	return key
}

func TestSealOpenRoundTrip(t *testing.T) {
	box, err := NewBox(testKey(t, 7))
	if err != nil {
		t.Fatalf("new box: %v", err)
	}
	plaintext := []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nsecret\n-----END OPENSSH PRIVATE KEY-----")
	sealed, err := box.Seal(plaintext)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if bytes.Contains(sealed, []byte("BEGIN OPENSSH")) {
		t.Fatal("ciphertext contains plaintext")
	}
	opened, err := box.Open(sealed)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("round trip mismatch")
	}
}

func TestOpenRejectsTamperingAndWrongKey(t *testing.T) {
	box, err := NewBox(testKey(t, 1))
	if err != nil {
		t.Fatalf("new box: %v", err)
	}
	sealed, err := box.Seal([]byte("super secret"))
	if err != nil {
		t.Fatalf("seal: %v", err)
	}

	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := box.Open(tampered); err == nil {
		t.Fatal("tampered ciphertext decrypted")
	}
	if _, err := box.Open(sealed[:3]); err == nil {
		t.Fatal("short ciphertext decrypted")
	}

	other, err := NewBox(testKey(t, 2))
	if err != nil {
		t.Fatalf("new box: %v", err)
	}
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("wrong key decrypted the secret")
	}
}

func TestSealUsesFreshNonce(t *testing.T) {
	box, err := NewBox(testKey(t, 3))
	if err != nil {
		t.Fatalf("new box: %v", err)
	}
	a, _ := box.Seal([]byte("same"))
	b, _ := box.Seal([]byte("same"))
	if bytes.Equal(a, b) {
		t.Fatal("identical ciphertext for repeated encryption (nonce reuse)")
	}
}

func TestNewBoxRejectsWrongKeySize(t *testing.T) {
	if _, err := NewBox([]byte("short")); err == nil {
		t.Fatal("accepted a short master key")
	}
	if _, err := NewBox(make([]byte, 16)); err == nil {
		t.Fatal("accepted a 16 byte master key")
	}
}

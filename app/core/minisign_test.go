package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

// sign builds a classic minisign signature file the way `minisign -S -l -t <comment>` does.
func sign(sk ed25519.PrivateKey, keyID []byte, data []byte, comment string) string {
	sig := ed25519.Sign(sk, data)
	line2 := base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), keyID...), sig...))
	global := ed25519.Sign(sk, append(append([]byte(nil), sig...), comment...))
	return "untrusted comment: signature\n" + line2 + "\ntrusted comment: " + comment + "\n" + base64.StdEncoding.EncodeToString(global) + "\n"
}

func TestMinisign(t *testing.T) {
	pub, sk, _ := ed25519.GenerateKey(rand.Reader)
	keyID := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	pubFile := "untrusted comment: minisign public key\n" + base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), keyID...), pub...)) + "\n"
	pk, err := ParsePublicKey(pubFile)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("the app binary")
	name := "poecrew-app-windows-amd64.exe"
	good := sign(sk, keyID, data, "poecrew 2.0.1 "+name)

	if err := CheckRelease(pk, data, good, "2.0.1", name); err != nil {
		t.Fatalf("good signature refused: %v", err)
	}
	if err := CheckRelease(pk, []byte("tampered"), good, "2.0.1", name); err == nil {
		t.Fatal("tampered file accepted")
	}
	if err := CheckRelease(pk, data, good, "2.0.2", name); err == nil {
		t.Fatal("old version accepted under a newer name")
	}
	// Changing the trusted comment breaks the global signature.
	forged := strings.Replace(good, "poecrew 2.0.1", "poecrew 2.0.9", 1)
	if _, err := VerifyMinisig(pk, data, forged); err == nil || !strings.Contains(err.Error(), "trusted comment") {
		t.Fatalf("forged comment: %v", err)
	}
	// Another key is refused.
	_, sk2, _ := ed25519.GenerateKey(rand.Reader)
	if err := CheckRelease(pk, data, sign(sk2, keyID, data, "poecrew 2.0.1 "+name), "2.0.1", name); err == nil {
		t.Fatal("foreign key accepted")
	}
	// Prehashed "ED" signatures are refused.
	ed := strings.Replace(good, base64.StdEncoding.EncodeToString([]byte("Ed"))[:2], "RU", 1)
	if _, err := VerifyMinisig(pk, data, ed); err == nil {
		t.Fatal("ED signature accepted")
	}
}

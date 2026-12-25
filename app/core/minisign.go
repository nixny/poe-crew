package core

// Checking update signatures (minisign, classic "Ed" mode), with the standard library only.
// The release workflow signs every file with `minisign -S -l` (infra/github/SIGNING.md). The app carries the
// project's public key and installs nothing whose signature does not check out.
//
// Format of a .minisig file:
//
//	untrusted comment: …                      (ignored)
//	base64("Ed" | key id (8) | signature (64)) signature over the file itself
//	trusted comment: poecrew <version> <file>
//	base64(global signature (64))             signature over signature | trusted comment
//
// Format of the public key file: an untrusted comment line, then base64("Ed" | key id (8) | public key (32)).

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
)

// PublicKey is a minisign public key.
type PublicKey struct {
	KeyID [8]byte
	Key   ed25519.PublicKey
}

// ParsePublicKey reads a minisign public key (the whole .pub file or just its base64 line).
func ParsePublicKey(text string) (*PublicKey, error) {
	line := ""
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "untrusted comment:") {
			line = l
		}
	}
	b, err := base64.StdEncoding.DecodeString(line)
	if err != nil || len(b) != 2+8+32 || string(b[:2]) != "Ed" {
		return nil, errors.New("minisign: bad public key")
	}
	pk := &PublicKey{Key: ed25519.PublicKey(append([]byte(nil), b[10:]...))}
	copy(pk.KeyID[:], b[2:10])
	return pk, nil
}

// VerifyMinisig checks a .minisig against the file content and returns the trusted comment.
// The caller must still check that the comment names the expected file and version.
func VerifyMinisig(pk *PublicKey, data []byte, sigFile string) (string, error) {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(sigFile), "\r\n", "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[2], "trusted comment: ") {
		return "", errors.New("minisign: bad signature file")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(sig) != 2+8+64 {
		return "", errors.New("minisign: bad signature")
	}
	if string(sig[:2]) != "Ed" {
		return "", errors.New("minisign: only classic Ed signatures are accepted")
	}
	if !bytes.Equal(sig[2:10], pk.KeyID[:]) {
		return "", errors.New("minisign: signed with another key")
	}
	if !ed25519.Verify(pk.Key, data, sig[10:]) {
		return "", errors.New("minisign: file does not match the signature")
	}
	comment := strings.TrimPrefix(lines[2], "trusted comment: ")
	global, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[3]))
	if err != nil || len(global) != 64 {
		return "", errors.New("minisign: bad global signature")
	}
	if !ed25519.Verify(pk.Key, append(append([]byte(nil), sig[10:]...), comment...), global) {
		return "", errors.New("minisign: trusted comment was changed")
	}
	return comment, nil
}

// CheckRelease verifies a downloaded release file: signature, and that the trusted comment is exactly
// "poecrew <version> <file>". This stops swapped files and replays of older versions under a newer name.
func CheckRelease(pk *PublicKey, data []byte, sigFile, version, fileName string) error {
	comment, err := VerifyMinisig(pk, data, sigFile)
	if err != nil {
		return err
	}
	if comment != "poecrew "+version+" "+fileName {
		return errors.New("minisign: signature is for another file or version")
	}
	return nil
}

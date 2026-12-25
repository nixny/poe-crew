// Package p2p is "Crew ohne Server" (v2/P2P-PLAN.md): every app keeps a full copy of its crew's data and
// exchanges it with the other apps. It works without a central server because every entry has exactly one
// author who signs it, so entries can travel through any member without anyone being able to forge them.
package p2p

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/edwards25519"
)

// Identity is a player's key pair. Its public half, written as text, is the player's ID in the crew.
type Identity struct {
	priv ed25519.PrivateKey
}

// NewIdentity makes a fresh key pair.
func NewIdentity() (*Identity, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Identity{priv: priv}, nil
}

// ErrKeyDamaged: the key file is there and holds no key.
var ErrKeyDamaged = errors.New("p2p: the key file is damaged")

// NewcomerIdentity is LoadIdentity for a player who is in no crew: a damaged key file is put aside, not deleted, and
// there is a new key. It kept them out of every crew for good (found by the Mac session, 24.12.). In a crew the damage
// has to show instead: with a new key they would be a stranger there without knowing it.
func NewcomerIdentity(path string) (*Identity, error) {
	id, err := LoadIdentity(path)
	if !errors.Is(err, ErrKeyDamaged) {
		return id, err
	}
	aside := path + ".damaged-" + time.Now().Format("20060102-150405")
	if err := os.Rename(path, aside); err != nil {
		return nil, err
	}
	log.Printf("%v (kept as %s), a new key takes its place", err, filepath.Base(aside))
	return LoadIdentity(path)
}

// LoadIdentity reads the key from path, or creates it there (readable only by the user) if it does not exist.
// Losing this file means losing the player's place in the crew, so the app offers a backup (P2P-PLAN.md §4).
func LoadIdentity(path string) (*Identity, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("%w: %s", ErrKeyDamaged, path)
		}
		return &Identity{priv: ed25519.NewKeyFromSeed(seed)}, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	id, err := NewIdentity()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	seed := base64.StdEncoding.EncodeToString(id.priv.Seed())
	return id, writeFileAtomic(path, []byte(seed+"\n"), 0o600)
}

// ID is the public key as text (43 characters).
func (i *Identity) ID() string {
	return base64.RawURLEncoding.EncodeToString(i.priv.Public().(ed25519.PublicKey))
}

func (i *Identity) sign(msg []byte) string {
	return base64.RawURLEncoding.EncodeToString(ed25519.Sign(i.priv, msg))
}

// verifySig checks that sig is id's signature of msg.
func verifySig(id string, msg []byte, sig string) bool {
	pub, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	s, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || len(s) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(ed25519.PublicKey(pub), msg, s)
}

// between is a cipher only this player and player id can use (X25519 with both players' keys): what opens with it was
// sealed by the other one. what says what it is for, so a message cannot be passed off as another kind.
func (i *Identity) between(id, what string) (cipher.AEAD, error) {
	pub, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return nil, errBadRecord
	}
	p, err := new(edwards25519.Point).SetBytes(pub)
	if err != nil {
		return nil, errBadRecord
	}
	theirs, err := ecdh.X25519().NewPublicKey(p.BytesMontgomery())
	if err != nil {
		return nil, errBadRecord
	}
	h := sha512.Sum512(i.priv.Seed()) // the scalar ed25519 itself uses
	mine, err := ecdh.X25519().NewPrivateKey(h[:32])
	if err != nil {
		return nil, err
	}
	secret, err := mine.ECDH(theirs)
	if err != nil {
		return nil, errBadRecord
	}
	key, err := hkdf.Key(sha256.New, secret, nil, "poecrew "+what, 32)
	if err != nil {
		return nil, err
	}
	return newGCM(key)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// sealWith and openWith put the random nonce in front of the ciphertext. what: as in between.
func sealWith(g cipher.AEAD, plain []byte, what string) []byte {
	nonce := make([]byte, g.NonceSize())
	rand.Read(nonce) // never fails (it would end the program)
	return g.Seal(nonce, nonce, plain, []byte(what))
}

func openWith(g cipher.AEAD, b []byte, what string) ([]byte, error) {
	if len(b) < g.NonceSize() {
		return nil, errBadRecord
	}
	plain, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte(what))
	if err != nil {
		return nil, errBadRecord
	}
	return plain, nil
}

// writeFileAtomic writes via a temporary file of its own, so a crash or a second writer never leaves half a file.
func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // gone after the rename; cleans up after a failure
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

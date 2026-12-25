package p2p

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"time"
)

var b64 = base64.RawURLEncoding

// MaxBlob is the largest file the crew shares: an animated picture (media.Default, which applies on top when a file is
// added in the app).
const MaxBlob = 10 << 20

// smallBlob is the largest file an app before 2.0.0-test.5 takes.
const smallBlob = 4 << 20

// FileTime is how long a file of that size may be under way: 100 KB a second go over a line with 1 Mbit/s.
func FileTime(size int64) time.Duration {
	return 15*time.Second + time.Duration(size)*time.Second/(100<<10)
}

// Blobs keeps the crew's files under their SHA-256, so the same name always means the same content and any
// member can hand a file on without being able to change it.
type Blobs struct {
	Dir string
}

var errBlobSum = errors.New("p2p: file does not match its fingerprint")

func validSum(sum string) bool {
	if len(sum) != 64 {
		return false
	}
	_, err := hex.DecodeString(sum)
	return err == nil
}

// Put stores data and returns its fingerprint.
func (b *Blobs) Put(data []byte) (string, error) {
	if len(data) > MaxBlob {
		return "", errors.New("p2p: file too large")
	}
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	if _, err := b.Get(sum); err == nil {
		now := time.Now()
		os.Chtimes(filepath.Join(b.Dir, sum), now, now) // as good as new, also for Tidy
		return sum, nil
	}
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return "", err
	}
	return sum, writeFileAtomic(filepath.Join(b.Dir, sum), data, 0o600)
}

// PutExpect stores data received from a peer, but only if it is the file that was asked for.
func (b *Blobs) PutExpect(data []byte, sum string) (string, error) {
	h := sha256.Sum256(data)
	if hex.EncodeToString(h[:]) != sum {
		return "", errBlobSum
	}
	return b.Put(data)
}

// Has tells whether the file is here.
func (b *Blobs) Has(sum string) bool {
	if !validSum(sum) {
		return false
	}
	_, err := os.Stat(filepath.Join(b.Dir, sum))
	return err == nil
}

// Get reads a file. One that is not what its fingerprint says (damaged, or changed by hand) goes: it counts as missing
// then, and the right one comes again from the others. Handed on, they would only refuse it.
func (b *Blobs) Get(sum string) ([]byte, error) {
	if !validSum(sum) {
		return nil, os.ErrNotExist
	}
	file := filepath.Join(b.Dir, sum)
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != sum {
		os.Remove(file)
		return nil, os.ErrNotExist
	}
	return data, nil
}

// Tidy removes the files that are not in need and came before the time given, and returns how many. Anything else in the
// folder stays.
func (b *Blobs) Tidy(need map[string]bool, before time.Time) (gone int) {
	ents, _ := os.ReadDir(b.Dir)
	for _, e := range ents {
		if need[e.Name()] || !validSum(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(before) && os.Remove(filepath.Join(b.Dir, e.Name())) == nil {
			gone++
		}
	}
	return gone
}

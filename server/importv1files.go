package server

// Taking over the files of a version 1 crew, after ImportV1: the players' pictures and the crew's uploaded songs and
// sounds. Only these folders of the 1.x copy are read: avatars/ and sounds/ (never token, host, tailnet or other
// files). Every file is checked like an upload; what does not pass is listed, not taken.
//
// 1.x pots → 2.0 lists (media.Themes):
//
//	sounds/fun/*                 random death sounds        → death_random
//	sounds/songs/tod/*           death songs (every 100th)  → song_death
//	sounds/songs/level/*         level songs                → song_good
//	sounds/songs/crew/*          crew songs                 → song_death
//	sounds/songs/mapserie/*      map streak songs           → song_good
//	sounds/songs/tod-69.mp3      the 69th death             → song_milestone
//	sounds/streak/<name>/*       death streak playlists     → streak:<name>
//	sounds/mapserie/<name>/*     map streak playlists       → mapserie:<name>
//
// The crew's own announcement of the 35th death (sounds/songs/durchsage.mp3) stays behind: it is the app's own sound now.
//
// A clip that is in two lists (a death streak and a map streak playlist of the same clips) is stored once and is
// in both.
//
// The sounds built into 1.x (its web/sounds folder) are not part of 2.0 and never go into the repository. On
// request (builtin) they are taken like uploads: fun/* → death_random, streak/* → streak:CS 1.6, 69.mp3 →
// song_milestone, 100.mp3 → song_death. Uploads come after them; the built-in 69th song comes only if the crew has none
// of its own, as in 1.x: that list holds one file.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"poecrew/media"
)

// V1Files tells what ImportV1Files took and what it left out (with the reason).
type V1Files struct {
	Pictures int
	Media    int
	Bytes    int64
	Skipped  []string // "sounds/songs/tod/x.mp3: media.too_long"
}

type v1File struct {
	path, rel, slot, kind, name string
}

// ImportV1Files adds the pictures and media of the 1.x copy in src to the crew ImportV1 made (res). builtin is the
// folder of the sounds built into 1.x, or "" to leave them out. Files go under dataDir like uploads.
func ImportV1Files(src, builtin, dataDir string, st *State, res V1Result, lim Limits, now int64) (V1Files, error) {
	var out V1Files
	cr := st.Crews[res.CrewID]
	if cr == nil {
		return out, fmt.Errorf("crew %q not found", res.CrewID)
	}
	byV1 := map[string]*Account{}
	var creator *Account
	for id := range cr.Members {
		a := st.Accounts[id]
		if a == nil || a.V1 == nil {
			continue
		}
		byV1[strings.ToLower(a.V1.Name)] = a
		if a.V1.Role == RoleCreator {
			creator = a
		}
	}
	if creator == nil {
		return out, fmt.Errorf("crew %q has no imported creator", res.CrewID)
	}

	// Pictures: 1.x named them by the player's name (avatarFile in 1.x), JPEG made by the browser.
	for k, a := range byV1 {
		h := sha256.Sum256([]byte(k))
		p := filepath.Join(src, "avatars", hex.EncodeToString(h[:8])+".jpg")
		b, ok := readRegular(p, lim.AvatarMaxBytes)
		if !ok {
			continue // no picture
		}
		b, ext := media.CleanPicture(b)
		if ext == "" {
			out.Skipped = append(out.Skipped, "avatars/"+filepath.Base(p)+" ("+a.V1.Name+"): file.type")
			continue
		}
		name := hashSecret(string(b))[:32] + "." + ext
		dst, err := dataPath(dataDir, "avatars", name)
		if err != nil {
			return out, err
		}
		if err := writeNew(dst, b); err != nil {
			return out, err
		}
		a.Avatar = name
		out.Pictures++
	}

	// Media: the built-in sounds first, then the crew's uploads.
	var files []v1File
	if builtin != "" {
		bi := len(files)
		files = append(files, v1Dir(builtin, "fun", "death_random", "sound")...)
		files = append(files, v1Dir(builtin, "streak", "streak:CS 1.6", "sound")...)
		files = append(files, v1One(builtin, "100.mp3", "song_death", "song")...)
		for i := bi; i < len(files); i++ {
			files[i].rel = "built-in " + files[i].rel
		}
	}
	files = append(files, v1Dir(src, "sounds/fun", "death_random", "sound")...)
	for _, p := range [][2]string{{"tod", "song_death"}, {"level", "song_good"}, {"crew", "song_death"}, {"mapserie", "song_good"}} {
		files = append(files, v1Dir(src, "sounds/songs/"+p[0], p[1], "song")...)
	}
	files = append(files, v1One(src, "sounds/songs/tod-69.mp3", "song_milestone", "song")...)
	for _, pl := range []string{"streak", "mapserie"} {
		for _, d := range subDirs(filepath.Join(src, "sounds", pl)) {
			files = append(files, v1Dir(src, "sounds/"+pl+"/"+d, pl+":"+d, "sound")...)
		}
	}
	if builtin != "" {
		for _, f := range v1One(builtin, "69.mp3", "song_milestone", "song") {
			f.rel = "built-in " + f.rel
			files = append(files, f)
		}
	}

	ml := media.Limits{QuotaBytes: lim.MediaQuotaBytes, SoundBytes: lim.SoundMaxBytes, SoundSeconds: lim.SoundMaxSeconds,
		SongBytes: lim.SongMaxBytes, SongSeconds: lim.SongMaxSeconds, GifBytes: lim.GifMaxBytes}
	dir, err := dataPath(dataDir, "crews", cr.ID, "media")
	if err != nil {
		return out, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, err
	}
	full := map[string]bool{} // lists for one file that have it
	for i, f := range files {
		if full[f.slot] {
			continue
		}
		skip := func(code string) { out.Skipped = append(out.Skipped, f.rel+": "+code) }
		if !media.ValidSlot(f.kind, f.slot) {
			skip("media.slot")
			continue
		}
		b, ok := readRegular(f.path, max(lim.SoundMaxBytes, lim.SongMaxBytes))
		if !ok {
			skip("file.too_big")
			continue
		}
		ext, secs, code := media.Check(f.kind, b, ml)
		if code != "" {
			skip(code)
			continue
		}
		if cr.MediaBytes+int64(len(b)) > lim.MediaQuotaBytes {
			skip("media.quota")
			continue
		}
		hash := hashSecret(string(b))
		id := mediaID(st, cr.ID, hash, f.slot)
		if id == "" {
			skip("media.duplicate")
			continue
		}
		name := media.CleanName(f.name)
		if name == "" {
			name = "Sound"
		}
		dst, err := dataPath(dir, hash+"."+ext)
		if err != nil {
			return out, err
		}
		if err := writeNew(dst, b); err != nil {
			return out, err
		}
		l, _ := media.ListOf(f.slot)
		full[f.slot] = l.Mode == media.One
		// One second apart in the order above: the pages show the crew's own files before the built-in ones.
		st.Media[id] = &Media{ID: id, CrewID: cr.ID, Hash: hash, Ext: ext, Kind: f.kind, Slot: f.slot, Name: name,
			Size: int64(len(b)), Seconds: secs, UploadedBy: creator.ID, Created: now + int64(i)}
		cr.MediaBytes += int64(len(b))
		out.Media++
		out.Bytes += int64(len(b))
	}
	return out, nil
}

// v1Dir lists the .mp3 files of base/rel (not below), sorted by name.
func v1Dir(base, rel, slot, kind string) []v1File {
	ents, _ := os.ReadDir(filepath.Join(base, filepath.FromSlash(rel)))
	var out []v1File
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(n, ".") || !strings.EqualFold(filepath.Ext(n), ".mp3") {
			continue
		}
		out = append(out, v1File{filepath.Join(base, filepath.FromSlash(rel), n), rel + "/" + n, slot, kind, strings.TrimSuffix(n, filepath.Ext(n))})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rel < out[j].rel })
	return out
}

// v1One is the single file base/rel if it is there.
func v1One(base, rel, slot, kind string) []v1File {
	p := filepath.Join(base, filepath.FromSlash(rel))
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return nil
	}
	n := filepath.Base(rel)
	return []v1File{{p, rel, slot, kind, strings.TrimSuffix(n, filepath.Ext(n))}}
}

// subDirs lists the folders in dir (not links, not hidden), sorted.
func subDirs(dir string) []string {
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// readRegular reads a regular file (no link) of at most limit bytes.
func readRegular(p string, limit int64) ([]byte, bool) {
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > limit {
		return nil, false
	}
	b, err := os.ReadFile(p)
	return b, err == nil
}

// writeNew writes a content-named file; one that is already there is the same content.
func writeNew(p string, b []byte) error {
	if _, err := os.Stat(p); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

package core

// Self-update (v2/FUNKTIONSPLAN.md, section 9; decision B: installed at app start).
//
//  1. Check: ask GitHub for the newest release of the version's channel (ChannelOf; "stable": tags without a dash,
//     "test": the newest release including pre-releases such as v2.1.0-test.1).
//  2. Download: the app file and its .minisig into the staging folder. Nothing is installed yet.
//  3. Verify: the signature must be valid AND its trusted comment must read "poecrew <version> <file>".
//     Anything else is thrown away.
//  4. Apply at the next app start (never while the game runs): the waiting file is checked once more (signature,
//     version, and that it is newer than the running program), the running program is renamed to ".prev", the new
//     one takes its place, and the app restarts. If the new version fails to start twice in a row, the app goes
//     back to ".prev" (see StartGuard).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ReleaseAPI is where releases are looked up. Replaceable for tests and forks.
var ReleaseAPI = "https://api.github.com/repos/nixny/poe-crew/releases?per_page=20"

// ProjectPublicKey is the project's minisign public key (the second line of poecrew.pub, .github/SIGNING.md). The app
// installs only updates signed with its secret key.
var ProjectPublicKey = "RWQjKHAvr82tAIi35WSEMjfhGeRIy1Z2buRYZr94MFOBZdCODalXp25J"

// Update is an available newer version.
type Update struct {
	Version  string
	AssetURL string
	SigURL   string
	FileName string
}

type ghRelease struct {
	TagName    string `json:"tag_name"`
	Prerelease bool   `json:"prerelease"`
	Draft      bool   `json:"draft"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// ChannelOf is the channel a running version follows: a published test version ("2.1.0-test.3") keeps getting test
// versions, every other one (a release, a build of one's own) gets releases only. The player chose it in the settings
// before; that choice is gone (nixny, 23.12.), and nobody is left without updates by it.
func ChannelOf(version string) string {
	if _, pre, ok := strings.Cut(version, "-"); ok && strings.HasPrefix(pre, "test") {
		return "test"
	}
	return "stable"
}

// CheckForUpdate returns the newest release of the channel that is newer than current and has assetName
// with a signature, or nil if there is none.
func CheckForUpdate(hc *http.Client, current, channel, assetName string) (*Update, error) {
	req, _ := http.NewRequest("GET", ReleaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release list: %d", resp.StatusCode)
	}
	var rels []ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rels); err != nil {
		return nil, err
	}
	secure := strings.HasPrefix(ReleaseAPI, "https://")
	var best *Update
	for _, r := range rels {
		v := strings.TrimPrefix(r.TagName, "v")
		if r.Draft || v == "" || (channel != "test" && (r.Prerelease || strings.Contains(v, "-"))) {
			continue
		}
		if !VersionNewer(v, current) || (best != nil && !VersionNewer(v, best.Version)) {
			continue
		}
		u := &Update{Version: v, FileName: assetName}
		for _, a := range r.Assets {
			if secure && !strings.HasPrefix(a.URL, "https://") {
				continue // the list came encrypted; a file it points to must too
			}
			switch a.Name {
			case assetName:
				u.AssetURL = a.URL
			case assetName + ".minisig":
				u.SigURL = a.URL
			}
		}
		if u.AssetURL != "" && u.SigURL != "" {
			best = u
		}
	}
	return best, nil
}

// ErrSignature: what came is not what the project signed. A download that broke off or found no room is not that.
var ErrSignature = errors.New("update: not the project's signature")

// Download fetches the update and its signature into dir and verifies them. On success the verified file waits at
// the returned path together with its signature and version (StagedPath); on any problem nothing is left behind.
func (u *Update) Download(hc *http.Client, dir string, progress func(done, total int64)) (string, error) {
	pk, err := ParsePublicKey(ProjectPublicKey)
	if err != nil {
		return "", errors.New("update: no project key built in, updates are disabled")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sig, err := fetch(hc, u.SigURL, 4<<10, nil)
	if err != nil {
		return "", err
	}
	data, err := fetch(hc, u.AssetURL, 200<<20, progress)
	if err != nil {
		return "", err
	}
	if err := CheckRelease(pk, data, string(sig), u.Version, u.FileName); err != nil {
		return "", fmt.Errorf("%w: %v", ErrSignature, err)
	}
	// The file itself comes last and in one step: whoever finds it finds a whole file with its signature and
	// version beside it. A full disk or an app ended in the middle leaves nothing that the next start would install.
	p := StagedPath(dir, u.FileName)
	ClearStaged(dir, u.FileName)
	for _, f := range []struct {
		path string
		data []byte
		mode os.FileMode
	}{{p + ".minisig", sig, 0o600}, {p + ".version", []byte(u.Version), 0o600}, {p, data, 0o755}} {
		if err := writeWhole(f.path, f.data, f.mode); err != nil {
			ClearStaged(dir, u.FileName)
			return "", err
		}
	}
	return p, nil
}

// StagedPath is where a downloaded update of the release file asset waits in the staging folder.
func StagedPath(dir, asset string) string { return filepath.Join(dir, asset+".new") }

// ClearStaged removes a waiting update and what belongs to it.
func ClearStaged(dir, asset string) {
	p := StagedPath(dir, asset)
	for _, f := range []string{p, p + ".part", p + ".minisig", p + ".version"} {
		os.Remove(f)
	}
}

// StagedVersion is the version that waits in the staging folder, or "". It is a note to save a second download,
// not a check: Staged checks.
func StagedVersion(dir, asset string) string {
	p := StagedPath(dir, asset)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	b, _ := os.ReadFile(p + ".version")
	return strings.TrimSpace(string(b))
}

// Staged reads the waiting update and checks it once more, right before it is installed: the project's signature
// for exactly this version and file, and that it is newer than the running version. The folder is only a folder:
// a file may have waited there since an older version of the app (and would take a newer, hand-installed one back),
// and whatever can write there would otherwise decide what the app becomes at its next start. Returns nil data if
// nothing waits. What does not pass is removed, so it is not tried at every start.
func Staged(dir, asset, running string) (data []byte, version string, err error) {
	p := StagedPath(dir, asset)
	if _, err := os.Stat(p); err != nil {
		return nil, "", nil
	}
	defer func() {
		if err != nil {
			ClearStaged(dir, asset)
		}
	}()
	pk, err := ParsePublicKey(ProjectPublicKey)
	if err != nil {
		return nil, "", errors.New("update: no project key built in, updates are disabled")
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() > 200<<20 {
		return nil, "", errors.New("update: the waiting file is not readable or too big")
	}
	sig, err := os.ReadFile(p + ".minisig")
	if err != nil {
		return nil, "", errors.New("update: the waiting file has no signature")
	}
	v, _ := os.ReadFile(p + ".version")
	version = strings.TrimSpace(string(v))
	if data, err = os.ReadFile(p); err != nil {
		return nil, "", err
	}
	if err := CheckRelease(pk, data, string(sig), version, asset); err != nil {
		return nil, "", err
	}
	if !VersionNewer(version, running) {
		return nil, "", fmt.Errorf("update: the waiting version %s is not newer than %s", version, running)
	}
	return data, version, nil
}

// writeWhole writes a file so that it is either there in full or not at all: under another name first, onto the
// disk, then renamed.
func writeWhole(path string, data []byte, mode os.FileMode) error {
	part := path + ".part"
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(part, path)
	}
	if err != nil {
		os.Remove(part)
	}
	return err
}

// fetchStall is how long a download may bring nothing before it is given up. There is no limit for the whole of it:
// the app is some 50 MB with the starter pack, and five minutes for all of it left a player on a slow line without
// an update for good (found by the infrastructure session, 27.12.).
var fetchStall = time.Minute

func fetch(hc *http.Client, url string, max int64, progress func(done, total int64)) ([]byte, error) {
	c := *hc
	c.Timeout = 0 // only standing still ends it (fetchStall)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		// GitHub hands downloads on to its file servers. Never from an encrypted address to a plain one.
		if len(via) >= 10 || (via[0].URL.Scheme == "https" && req.URL.Scheme != "https") {
			return errors.New("download: refused redirect")
		}
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	still := time.AfterFunc(fetchStall, cancel)
	defer still.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download: %d", resp.StatusCode)
	}
	var out []byte
	buf := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			still.Reset(fetchStall)
		}
		out = append(out, buf[:n]...)
		if int64(len(out)) > max {
			return nil, errors.New("download: too big")
		}
		if progress != nil {
			progress(int64(len(out)), resp.ContentLength)
		}
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// ApplyStaged installs the waiting update of the release file asset over exe, keeping the old program as
// exe+".prev". running is the version of the running program. Returns the installed version, or "" if nothing
// waited. On Windows a running program cannot be overwritten but it can be renamed, which is why the old one is
// moved aside first. What gets installed are the very bytes that were just checked (Staged), written next to the
// program: the staging folder may be on another drive, where a rename would not work.
func ApplyStaged(exe, stagingDir, asset, running string) (string, error) {
	data, ver, err := Staged(stagingDir, asset, running)
	if err != nil || data == nil {
		return "", err
	}
	if err := swapIn(exe, data); err != nil {
		return "", err
	}
	ClearStaged(stagingDir, asset)
	return ver, nil
}

// swapIn puts a program where exe is; what was there stays beside it as exe.prev. After an error nothing has changed.
func swapIn(exe string, data []byte) error {
	fresh := exe + ".new"
	if err := writeWhole(fresh, data, 0o755); err != nil {
		return err
	}
	prev := exe + ".prev"
	os.Remove(prev)
	if err := os.Rename(exe, prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		os.Remove(fresh)
		return err
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(prev, exe) // put the old one back
		os.Remove(fresh)
		return err
	}
	return nil
}

// PutProgram copies the program from to exe, for the app that sets itself up (app/desktop/install.go). What was there
// stays beside it as after an update. The copy is an ordinary file of this PC, without Windows' mark of a download: the
// player has let this very program run already.
func PutProgram(from, exe string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return swapIn(exe, data)
}

// StartGuard protects against a broken update. Call Starting() first thing at start and Started() once the app
// works (its page is up). If two starts in a row never reached Started(), Starting() puts ".prev" back and
// returns true; the caller should then restart.
type StartGuard struct {
	Exe  string
	File string // marker file, e.g. in the staging folder
}

func (g StartGuard) Starting() (rolledBack bool) {
	b, _ := os.ReadFile(g.File)
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	if n >= 2 {
		if _, err := os.Stat(g.Exe + ".prev"); err == nil {
			bad := g.Exe + ".bad"
			os.RemoveAll(bad) // the Mac app is a folder (Crew.app), and an earlier .bad may still be there
			if os.Rename(g.Exe, bad) == nil && os.Rename(g.Exe+".prev", g.Exe) == nil {
				os.Remove(g.File)
				return true
			}
		}
		os.Remove(g.File) // nothing to go back to: give up guarding rather than loop
		return false
	}
	os.WriteFile(g.File, []byte(strconv.Itoa(n+1)), 0o600)
	return false
}

func (g StartGuard) Started() { os.Remove(g.File) }

// VersionNewer reports whether a is newer than b ("2.1.0" > "2.0.9"; "2.1.0" > "2.1.0-test.3";
// "2.1.0-test.2" > "2.1.0-test.1").
func VersionNewer(a, b string) bool {
	ab, apre, _ := strings.Cut(a, "-")
	bb, bpre, _ := strings.Cut(b, "-")
	pa, pb := strings.Split(ab, "."), strings.Split(bb, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	switch {
	case apre == bpre:
		return false
	case apre == "": // a release beats any pre-release of the same version
		return true
	case bpre == "":
		return false
	}
	na, nb := lastNum(apre), lastNum(bpre)
	if na != nb {
		return na > nb
	}
	return apre > bpre
}

func lastNum(s string) int {
	i := strings.LastIndexAny(s, ".-")
	n, _ := strconv.Atoi(s[i+1:])
	return n
}

// UpdateCheckEvery is how often the running app looks for updates (it installs them at the next start).
const UpdateCheckEvery = 6 * time.Hour

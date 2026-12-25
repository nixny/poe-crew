package core

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestVersionNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"2.1.0", "2.0.9", true}, {"2.0.10", "2.0.9", true}, {"2.0.9", "2.0.10", false},
		{"2.1.0", "2.1.0-test.3", true}, {"2.1.0-test.3", "2.1.0", false},
		{"2.1.0-test.2", "2.1.0-test.1", true}, {"2.1.0-test.10", "2.1.0-test.9", true},
		{"2.0.0", "2.0.0", false}, {"2.0.0", "2.0.0-dev", true},
	} {
		if got := VersionNewer(c.a, c.b); got != c.want {
			t.Errorf("VersionNewer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

// releaseServer imitates GitHub: a release list and the files, signed with a test key.
func releaseServer(t *testing.T, files map[string][]byte, releases []map[string]any) *httptest.Server {
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		for _, rel := range releases {
			var assets []map[string]string
			for _, n := range rel["files"].([]string) {
				assets = append(assets, map[string]string{"name": n, "browser_download_url": srv.URL + "/dl/" + n})
			}
			rel["assets"] = assets
		}
		json.NewEncoder(w).Encode(releases)
	})
	mux.HandleFunc("/dl/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.PathValue("name")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateFlow(t *testing.T) {
	pub, sk, _ := ed25519.GenerateKey(rand.Reader)
	keyID := []byte("poecrew1")
	old := ProjectPublicKey
	ProjectPublicKey = base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), keyID...), pub...))
	t.Cleanup(func() { ProjectPublicKey = old })

	name := "poecrew-app-windows-amd64.exe"
	newBin := []byte("version 2.1.0")
	testBin := []byte("version 2.2.0-test.1")
	files := map[string][]byte{
		name:                     newBin,
		name + ".minisig":        []byte(sign(sk, keyID, newBin, "poecrew 2.1.0 "+name)),
		"t-" + name:              testBin,
		"t-" + name + ".minisig": []byte(sign(sk, keyID, testBin, "poecrew 2.2.0-test.1 "+name)),
	}
	srv := releaseServer(t, files, []map[string]any{
		{"tag_name": "v2.2.0-test.1", "prerelease": true, "files": []string{}}, // files renamed below
		{"tag_name": "v2.1.0", "prerelease": false, "files": []string{name, name + ".minisig"}},
		{"tag_name": "v2.0.5", "prerelease": false, "files": []string{name, name + ".minisig"}},
	})
	ReleaseAPI = srv.URL + "/releases"
	t.Cleanup(func() { ReleaseAPI = "" })

	// Stable channel picks 2.1.0, not the test release and not the older one.
	u, err := CheckForUpdate(srv.Client(), "2.0.0", "stable", name)
	if err != nil || u == nil || u.Version != "2.1.0" {
		t.Fatalf("check: %+v %v", u, err)
	}
	if u2, _ := CheckForUpdate(srv.Client(), "2.1.0", "stable", name); u2 != nil {
		t.Fatalf("already current, got %+v", u2)
	}

	// Download and verify, then apply over a fake installed program.
	dir := t.TempDir()
	staging := filepath.Join(dir, "staging")
	var lastDone int64
	if _, err := u.Download(srv.Client(), staging, func(d, _ int64) { lastDone = d }); err != nil {
		t.Fatalf("download: %v", err)
	}
	if lastDone != int64(len(newBin)) {
		t.Fatalf("progress: %d", lastDone)
	}
	exe := filepath.Join(dir, name)
	os.WriteFile(exe, []byte("version 2.0.0"), 0o755)
	ver, err := ApplyStaged(exe, staging, name, "2.0.0")
	if err != nil || ver != "2.1.0" {
		t.Fatalf("apply: %q %v", ver, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "version 2.1.0" {
		t.Fatalf("installed: %q", b)
	}
	if b, _ := os.ReadFile(exe + ".prev"); string(b) != "version 2.0.0" {
		t.Fatalf("previous kept: %q", b)
	}
	if ver, _ := ApplyStaged(exe, staging, name, "2.1.0"); ver != "" {
		t.Fatal("applied twice")
	}
	if m, _ := filepath.Glob(filepath.Join(staging, "*")); len(m) != 0 {
		t.Fatalf("left in the staging folder: %v", m)
	}

	// A tampered download is refused and nothing is staged.
	files[name] = []byte("evil")
	if _, err := u.Download(srv.Client(), filepath.Join(dir, "s2"), nil); err == nil {
		t.Fatal("tampered update accepted")
	}
	if m, _ := filepath.Glob(filepath.Join(dir, "s2", "*.new")); len(m) != 0 {
		t.Fatal("tampered file staged")
	}
}

// The staging folder is only a folder: what waits there is checked again right before it is installed (review
// 24.12.). A version that waited since an older app must not take a newer, hand-installed one back, and a file that
// somebody put there must not become the app.
func TestStagedIsCheckedAgain(t *testing.T) {
	pub, sk, _ := ed25519.GenerateKey(rand.Reader)
	keyID := []byte("poecrew1")
	old := ProjectPublicKey
	ProjectPublicKey = base64.StdEncoding.EncodeToString(append(append([]byte("Ed"), keyID...), pub...))
	t.Cleanup(func() { ProjectPublicKey = old })
	name := "poecrew-app-windows-amd64.exe"
	bin := []byte("version 2.1.0")
	good := sign(sk, keyID, bin, "poecrew 2.1.0 "+name)

	for _, c := range []struct {
		what, running    string
		data             []byte
		sig, version, as string
		wantVer          string
		wantErr          bool
	}{
		{"a good one", "2.0.0", bin, good, "2.1.0", name, "2.1.0", false},
		{"older than the running version", "2.2.0", bin, good, "2.1.0", name, "", true},
		{"the running version itself", "2.1.0", bin, good, "2.1.0", name, "", true},
		{"no signature", "2.0.0", bin, "", "2.1.0", name, "", true},
		{"signed for another version", "2.0.0", bin, good, "9.9.9", name, "", true},
		{"changed after signing", "2.0.0", []byte("evil"), good, "2.1.0", name, "", true},
		{"a file of another name", "2.0.0", bin, good, "2.1.0", "x", "", false},
	} {
		dir := t.TempDir()
		staging := filepath.Join(dir, "updates")
		os.MkdirAll(staging, 0o700)
		exe := filepath.Join(dir, name)
		os.WriteFile(exe, []byte("installed"), 0o755)
		p := StagedPath(staging, c.as)
		os.WriteFile(p, c.data, 0o755)
		os.WriteFile(p+".version", []byte(c.version), 0o600)
		if c.sig != "" {
			os.WriteFile(p+".minisig", []byte(c.sig), 0o600)
		}
		ver, err := ApplyStaged(exe, staging, name, c.running)
		if ver != c.wantVer || (err != nil) != c.wantErr {
			t.Fatalf("%s: installed %q, %v", c.what, ver, err)
		}
		b, _ := os.ReadFile(exe)
		if want := map[bool]string{true: "version 2.1.0", false: "installed"}[c.wantVer != ""]; string(b) != want {
			t.Fatalf("%s: the program is now %q", c.what, b)
		}
		if _, err := os.Stat(StagedPath(staging, name)); err == nil {
			t.Fatalf("%s: stays in the folder and would be tried at every start", c.what)
		}
	}

	// A download that ended in the middle leaves no file the next start would install.
	dir := t.TempDir()
	os.WriteFile(StagedPath(dir, name)+".part", bin[:5], 0o755)
	exe := filepath.Join(dir, "app.exe")
	os.WriteFile(exe, []byte("installed"), 0o755)
	if ver, err := ApplyStaged(exe, dir, name, "2.0.0"); ver != "" || err != nil {
		t.Fatalf("half a download installed: %q, %v", ver, err)
	}
	if StagedVersion(dir, name) != "" {
		t.Fatal("half a download counts as waiting")
	}
}

// A list that came encrypted must not point to a file that does not.
func TestUpdateFilesOnlyEncrypted(t *testing.T) {
	name := "poecrew-app-windows-amd64.exe"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{"tag_name": "v2.1.0", "assets": []map[string]string{
			{"name": name, "browser_download_url": "http://example.invalid/" + name},
			{"name": name + ".minisig", "browser_download_url": "http://example.invalid/" + name + ".minisig"}}}})
	}))
	defer srv.Close()
	ReleaseAPI = srv.URL + "/releases"
	t.Cleanup(func() { ReleaseAPI = "" })
	if u, err := CheckForUpdate(srv.Client(), "2.0.0", "stable", name); u != nil || err != nil {
		t.Fatalf("offered a file over a plain address: %+v, %v", u, err)
	}
}

func TestStartGuardRollsBack(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "app.exe")
	os.WriteFile(exe, []byte("new broken"), 0o755)
	os.WriteFile(exe+".prev", []byte("old good"), 0o755)
	g := StartGuard{Exe: exe, File: filepath.Join(dir, "starting")}
	if g.Starting() || g.Starting() { // two starts that never got going
		t.Fatal("rolled back too early")
	}
	if !g.Starting() {
		t.Fatal("no rollback after two failed starts")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old good" {
		t.Fatalf("after rollback: %q", b)
	}
	// A good start clears the counter.
	g.Starting()
	g.Started()
	if _, err := os.Stat(g.File); err == nil {
		t.Fatal("marker left after a good start")
	}
}

// The Mac app is a folder (Crew.app): a rollback works there too, also when an earlier rollback left a .bad behind.
func TestStartGuardRollsBackFolder(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Crew.app")
	for _, p := range []string{app, app + ".prev", app + ".bad"} {
		os.MkdirAll(p, 0o755)
	}
	os.WriteFile(filepath.Join(app, "v"), []byte("new broken"), 0o644)
	os.WriteFile(filepath.Join(app+".prev", "v"), []byte("old good"), 0o644)
	os.WriteFile(filepath.Join(app+".bad", "v"), []byte("older broken"), 0o644)
	g := StartGuard{Exe: app, File: filepath.Join(dir, "starting")}
	g.Starting()
	g.Starting()
	if !g.Starting() {
		t.Fatal("no rollback of the folder")
	}
	if b, _ := os.ReadFile(filepath.Join(app, "v")); string(b) != "old good" {
		t.Fatalf("after rollback: %q", b)
	}
}

// The project's release key is set and in the classic minisign format the app can check (Ed25519, "RW…"; see
// .github/SIGNING.md: minisign 2 needs -E).
func TestProjectPublicKey(t *testing.T) {
	if _, err := ParsePublicKey(ProjectPublicKey); err != nil {
		t.Fatalf("project key: %v", err)
	}
}

// A published test version follows test versions; a release and a build of one's own follow releases only.
func TestChannelOf(t *testing.T) {
	for v, want := range map[string]string{"2.1.0": "stable", "2.1.0-test.3": "test", "2.0.0-mactest.38": "stable", "dev": "stable", "": "stable"} {
		if got := ChannelOf(v); got != want {
			t.Errorf("ChannelOf(%q) = %q, want %q", v, got, want)
		}
	}
}

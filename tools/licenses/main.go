// Command licenses writes server/web/licenses.txt: the licence texts of everything by others that is inside the
// programs. Those licences ask for their text wherever a program goes, and players get only the program. So the file is
// in the server's web folder, which the apps carry too. The test says when it is out of date:
//
//	go run ./tools/licenses
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const outFile = "server/web/licenses.txt"

// programs is what the release builds (.github/workflows/release.yml, docker/Dockerfile, app/*/build.sh).
var programs = []struct{ goos, goarch, cgo, pkg string }{
	{"windows", "amd64", "0", "./app/desktop"},
	{"darwin", "arm64", "1", "./app/desktop"},
	{"linux", "amd64", "0", "./cmd/poecrew-server"},
	{"linux", "arm64", "0", "./cmd/poecrew-server"},
}

// buildTags is what the programs are built with: Tailscale's own web page, which nothing here uses, stays out. It has
// parts by many others whose licence texts are in no module.
const buildTags = "ts_omit_webclient"

const head = `Crew uses these open-source components. Their licence notices are below.

Crew itself is under the GNU Affero General Public License 3.0. The fonts Inter and Chakra Petch are under the SIL Open
Font License 1.1 (fonts/OFL-Inter.txt and fonts/OFL-ChakraPetch.txt next to this file).

This file is written by tools/licenses.
`

// goItself is in every program but no module. Its licence is word for word the one of golang.org/x/sys.
const goItself, likeGo = "Go (runtime and standard library)", "golang.org/x/sys"

// data is what the programs carry from others without its being a module: its licence lies next to this file.
var data = map[string]string{
	"repoe-fork-poe2.txt": "github.com/repoe-fork/poe2 (names of items, modifiers, passive tree and which picture belongs to what)",
}

func main() {
	text, err := licenses(".")
	if err == nil {
		err = os.WriteFile(outFile, text, 0o644)
	}
	if err != nil {
		log.Fatal(err)
	}
}

type listed struct {
	Dir        string
	EmbedFiles []string
	Module     *struct {
		Path, Dir string
		Main      bool
	}
}

var licenseName = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice)(\.(txt|md))?$`)

// licenses collects the texts for the project in root. Whoever has the same text shares it.
func licenses(root string) ([]byte, error) {
	by := map[string][]string{} // text → whose it is
	modules := map[string]bool{}
	seen := map[string]bool{}
	for _, p := range programs {
		pkgs, err := deps(root, p.goos, p.goarch, p.cgo, p.pkg)
		if err != nil {
			return nil, err
		}
		for _, pkg := range pkgs {
			if pkg.Module == nil || pkg.Module.Main {
				continue
			}
			modules[pkg.Module.Path] = true
			// a part of a module can come from somewhere else and bring a text of its own, and so can a file in it
			dirs := []string{pkg.Dir}
			for _, f := range pkg.EmbedFiles {
				dirs = append(dirs, filepath.Dir(filepath.Join(pkg.Dir, f)))
			}
			for _, dir := range dirs {
				for ; !seen[dir] && strings.HasPrefix(dir, pkg.Module.Dir); dir = filepath.Dir(dir) {
					seen[dir] = true
					rel, _ := filepath.Rel(pkg.Module.Dir, dir)
					if err := read(by, dir, filepath.ToSlash(filepath.Join(pkg.Module.Path, rel))); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	for file, name := range data {
		b, err := os.ReadFile(filepath.Join(root, "tools", "licenses", file))
		if err != nil {
			return nil, err
		}
		add(by, string(b), name)
	}
	has := map[string]bool{}
	for text, names := range by {
		if slices.Contains(names, likeGo) {
			names = append(names, goItself)
		}
		slices.Sort(names)
		by[text] = slices.Compact(names)
		for _, n := range names {
			has[n] = true
		}
	}
	for m := range modules {
		if !has[m] {
			return nil, fmt.Errorf("%s has no licence file", m)
		}
	}
	if !has[goItself] {
		return nil, errors.New(likeGo + " is gone: Go's own licence needs another place to come from")
	}
	texts := make([]string, 0, len(by))
	for text := range by {
		texts = append(texts, text)
	}
	slices.SortFunc(texts, func(a, b string) int { return strings.Compare(by[a][0], by[b][0]) })
	var out bytes.Buffer
	out.WriteString(head)
	for _, text := range texts {
		fmt.Fprintf(&out, "\n%s\n%s\n%s\n\n%s\n", strings.Repeat("=", 80), strings.Join(by[text], "\n"), strings.Repeat("-", 80), text)
	}
	return out.Bytes(), nil
}

// read adds the licence texts that lie in dir.
func read(by map[string][]string, dir, name string) error {
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.IsDir() || !licenseName.MatchString(f.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return err
		}
		add(by, string(b), name)
	}
	return nil
}

func add(by map[string][]string, text, name string) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " \t")
	}
	text = strings.Trim(strings.Join(lines, "\n"), "\n")
	by[text] = append(by[text], name)
}

// deps asks go which packages a program is made of. Nothing is built.
func deps(root, goos, goarch, cgo, pkg string) ([]listed, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=Dir,EmbedFiles,Module", pkg)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED="+cgo, "GOFLAGS=-tags="+buildTags)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list for %s: %w: %s", goos, err, stderr.String())
	}
	var pkgs []listed
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p listed
		if err := dec.Decode(&p); err == io.EOF {
			return pkgs, nil
		} else if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
}

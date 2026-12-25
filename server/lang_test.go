package server

// The language check (v2/FUNKTIONSPLAN.md, section 7). Runs with the other tests on every change and on GitHub:
//   - every key used in app.js, every error code the server sends and every media slot has an English text;
//   - every other language has the same keys as English (missing ones fall back to English at runtime,
//     but a contributor should see them listed);
//   - placeholders like {name} are the same in every language.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func loadLangFile(t *testing.T, code string) map[string]string {
	t.Helper()
	b, err := webFS.ReadFile("web/lang/" + code + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s.json: %v", code, err)
	}
	return m
}

func placeholders(s string) string {
	ps := regexp.MustCompile(`\{[a-zA-Z]+\}`).FindAllString(s, -1)
	sort.Strings(ps)
	return strings.Join(ps, ",")
}

func TestLanguageFiles(t *testing.T) {
	en := loadLangFile(t, "en")

	// Keys used literally in the dashboard, the OBS page and the viewer page.
	for _, file := range []string{"app.js", "obs.js", "view.js"} {
		js, err := webFS.ReadFile("web/" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])t\('([a-z_]+\.[a-z_.]+)'\s*[,)]`).FindAllStringSubmatch(string(js), -1) {
			if _, ok := en[m[1]]; !ok {
				t.Errorf("en.json is missing %q (used in %s)", m[1], file)
			}
		}
	}
	// Keys built at runtime: roles, kinds, slots.
	for _, r := range []string{RoleCreator, RoleMember} {
		if _, ok := en["role."+r]; !ok {
			t.Errorf("en.json is missing role.%s", r)
		}
	}
	for kind, slots := range mediaSlots {
		if _, ok := en["kind."+kind]; !ok {
			t.Errorf("en.json is missing kind.%s", kind)
		}
		for _, s := range slots {
			if _, ok := en["slot."+s]; !ok {
				t.Errorf("en.json is missing slot.%s", s)
			}
		}
	}
	// Every error code the server can send.
	files, _ := filepath.Glob("*.go")
	codeRe := regexp.MustCompile(`(?:fail\(http\.[A-Za-z]+, |"error": )"([a-z_]+(?:\.[a-z_]+)*)"`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, _ := os.ReadFile(f)
		for _, m := range codeRe.FindAllStringSubmatch(string(src), -1) {
			if _, ok := en["err."+m[1]]; !ok {
				t.Errorf("en.json is missing err.%s (sent by %s)", m[1], f)
			}
		}
	}

	// Other languages: same keys, same placeholders.
	entries, _ := webFS.ReadDir("web/lang")
	for _, e := range entries {
		code := strings.TrimSuffix(e.Name(), ".json")
		if e.IsDir() || code == e.Name() || code == "en" { // lang/titles/ holds the titles' texts, no language
			continue
		}
		other := loadLangFile(t, code)
		if other["_name"] == "" {
			t.Errorf("%s.json has no _name", code)
		}
		for k, v := range en {
			ov, ok := other[k]
			if !ok {
				t.Errorf("%s.json is missing %q", code, k)
				continue
			}
			if placeholders(v) != placeholders(ov) {
				t.Errorf("%s.json %q: placeholders %q, English has %q", code, k, placeholders(ov), placeholders(v))
			}
		}
		for k := range other {
			if _, ok := en[k]; !ok {
				t.Errorf("%s.json has %q, which English does not have", code, k)
			}
		}
	}
}

package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
)

// TestLanguageFiles: every key used by the app page and the overlay pages exists in English, and German has exactly the same keys.
func TestLanguageFiles(t *testing.T) {
	load := func(code string) map[string]string {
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
	en, de := load("en"), load("de")
	var js []byte
	for _, f := range []string{"web/app.js", "web/overlay.js", "web/overlay-demo.js", "web/tools.js", "web/craftwords.js", "web/card.js", "web/crafting.js", "web/craftsim.js"} {
		b, err := webFS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		js = append(append(js, '\n'), b...)
	}
	// Only whole keys: t('overlay.demo.s' + n) builds its key and is not checked here.
	for _, m := range regexp.MustCompile(`(?:^|[^A-Za-z0-9_.])t\('([a-z_0-9]+(?:\.[a-z_0-9]+)*)'\s*[,)]`).FindAllStringSubmatch(string(js), -1) {
		if _, ok := en[m[1]]; !ok {
			t.Errorf("en.json is missing %q", m[1])
		}
	}
	for _, code := range []string{"app.outdated", "auth.required", "network", "server.unreachable", "server.missing", "code.invalid", "settings.save"} {
		if _, ok := en["err."+code]; !ok {
			t.Errorf("en.json is missing err.%s", code)
		}
	}
	gap := regexp.MustCompile(`\{\w+\}`)
	gaps := func(s string) []string {
		l := gap.FindAllString(s, -1)
		slices.Sort(l)
		return slices.Compact(l)
	}
	for k := range en {
		if _, ok := de[k]; !ok {
			t.Errorf("de.json is missing %q", k)
		} else if a, b := gaps(en[k]), gaps(de[k]); !slices.Equal(a, b) { // one of them would be shown as "{name}"
			t.Errorf("%q has the gaps %v in English and %v in German", k, a, b)
		}
	}
	for k := range de {
		if _, ok := en[k]; !ok {
			t.Errorf("de.json has extra %q", k)
		}
	}
}

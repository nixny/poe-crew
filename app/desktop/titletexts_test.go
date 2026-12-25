package main

import (
	"encoding/json"
	"os"
	"testing"
)

// The titles' texts (lang/titles/<lang>.json): German and English have the same keys, and the dashboard's copy
// is the app's.
func TestTitleTexts(t *testing.T) {
	read := func(p string) map[string]string {
		t.Helper()
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
		return m
	}
	for _, l := range []string{"de", "en"} {
		app, dash := read("web/lang/titles/"+l+".json"), read("../../server/web/lang/titles/"+l+".json")
		if len(app) != len(dash) {
			t.Errorf("%s: app %d keys, dashboard %d", l, len(app), len(dash))
		}
		for k, v := range app {
			if dash[k] != v {
				t.Errorf("%s: %q differs between app and dashboard", l, k)
			}
		}
	}
	de, en := read("web/lang/titles/de.json"), read("web/lang/titles/en.json")
	for k := range de {
		if en[k] == "" {
			t.Errorf("en is missing %q", k)
		}
	}
	for k := range en {
		if de[k] == "" {
			t.Errorf("de is missing %q", k)
		}
	}
}

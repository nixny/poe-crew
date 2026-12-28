package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The privacy policy says the same in the app as in docs/, and the buttons it names are called that in the app.
func TestPrivacyPolicy(t *testing.T) {
	for lang, file := range map[string]string{"de": "de/datenschutz.md", "en": "en/privacy.md"} {
		raw, err := webFS.ReadFile("web/lang/" + lang + ".json")
		if err != nil {
			t.Fatal(err)
		}
		app := map[string]string{}
		if err := json.Unmarshal(raw, &app); err != nil {
			t.Fatal(err)
		}
		doc, err := os.ReadFile("../../docs/" + file)
		if err != nil {
			t.Fatal(err)
		}
		// In docs/ the lines are wrapped and an address at the end of a paragraph is a link.
		text := regexp.MustCompile(`\[[^\]]+\]\((https://[^)]+)\)\.`).ReplaceAllString(string(doc), "$1")
		sections := strings.Split(text, "\n## ")
		plain := func(s string) string { return strings.Join(strings.Fields(s), " ") }
		if asof := app["privacy.asof"]; asof == "" || !strings.Contains(sections[0], asof) {
			t.Errorf("%s: the app says %q, docs/ has another date", lang, asof)
		}
		all := ""
		for i, s := range sections[1:] {
			title, body, _ := strings.Cut(s, "\n")
			h, p := app[fmt.Sprintf("privacy.h%d", i+1)], app[fmt.Sprintf("privacy.p%d", i+1)]
			if h != title || plain(p) != plain(body) {
				t.Errorf("%s: section %d differs\napp:  %s: %s\ndocs: %s: %s", lang, i+1, h, plain(p), title, plain(body))
			}
			all += p
		}
		if h := app[fmt.Sprintf("privacy.h%d", len(sections))]; h != "" {
			t.Errorf("%s: %q is missing in docs/", lang, h)
		}
		for _, key := range []string{"bug.title", "bug.contact", "bug.github_open", "profile.delete_button", "uninstall.btn"} {
			if app[key] == "" || !strings.Contains(all, app[key]) {
				t.Errorf("%s: the policy names the button %s, which is called %q now", lang, key, app[key])
			}
		}
	}
}

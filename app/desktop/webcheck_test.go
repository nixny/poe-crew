package main

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Every function the pages call by name is defined in the page (or is the browser's or another script's): removing
// a helper still in use broke the dashboard's campaign page (crewNotices, 22.12.) without any test noticing. A
// cheap check without a browser: strings and comments out, then each name(…) not after a dot must be defined.
func TestPagesCallOnlyWhatExists(t *testing.T) {
	globals := map[string]bool{}
	for _, g := range strings.Fields(`setTimeout FileReader clearTimeout setInterval clearInterval fetch String Number Boolean Array Object JSON
		Math Date Promise Set Map URL URLSearchParams Error parseInt parseFloat isNaN isFinite encodeURIComponent decodeURIComponent
		requestAnimationFrame addEventListener removeEventListener scrollTo scrollBy Audio Blob Image Event getComputedStyle SpeechSynthesisUtterance atob btoa
		Intl RegExp Symbol IntersectionObserver MutationObserver ResizeObserver Uint8Array matchMedia crewWelcome crewTurn
		if for while switch catch function return typeof new await async void delete in of do else try throw case super`) {
		globals[g] = true
	}
	// Comments, strings, template strings and regular expressions (after ( , = : ! & | ? { ;) go; the character
	// before a regular expression stays ($1).
	strip := regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*|'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"|` + "`(?:\\\\.|[^`\\\\])*`" +
		`|([(,=:!&|?{;]\s*)/(?:\\.|\[(?:\\.|[^\]\\])*\]|[^/\\\n])+/[a-z]*`)
	defs := []*regexp.Regexp{
		regexp.MustCompile(`\bfunction\s+([A-Za-z_$][\w$]*)`),
		regexp.MustCompile(`\b(?:const|let|var)\s+([A-Za-z_$][\w$]*)`),
		regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*=>`),
		regexp.MustCompile(`window\.([A-Za-z_$][\w$]*)\s*=`),
		regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*\([^()]*\)\s*\{`), // a method written short: name(…) {
	}
	params := regexp.MustCompile(`\(([^()]*)\)\s*=>|function\s*[\w$]*\s*\(([^)]*)\)|(?:const|let|var)\s*\{([^}]*)\}`)
	calls := regexp.MustCompile(`(^|[^.\w$]|\.\.\.)([A-Za-z_$][\w$]*)\s*\(`) // after a dot a method, after ... a spread call
	// Each page with the scripts it shares one scope with (they use each other's functions).
	for _, page := range [][]string{{"web/app.js", "web/keys.js", "web/buildfile.js", "web/worth.js", "web/charbuild.js"}, {"web/overlay.js", "web/keys.js", "web/worth.js", "web/glance.js", "web/buildtree.js"}, {"web/card.js", "web/worth.js", "web/craftwords.js", "web/klick.js"}, {"web/overlay-demo.js", "web/overlay.js", "web/keys.js", "web/worth.js", "web/glance.js", "web/buildtree.js"}, {"web/tools.js", "web/keys.js", "web/worth.js", "web/art.js", "web/buildfile.js", "web/buildtree.js", "web/buildview.js", "web/craftwords.js", "web/crafting.js", "web/craftsim.js"},
		{"../../server/web/app.js", "../../server/web/stats.js"}} {
		f, src := page[0], ""
		for _, name := range page {
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			src += strip.ReplaceAllString(string(b), "$1''") + "\n"
		}
		defined := map[string]bool{}
		for _, re := range defs {
			for _, m := range re.FindAllStringSubmatch(src, -1) {
				defined[m[1]] = true
			}
		}
		for _, m := range params.FindAllStringSubmatch(src, -1) {
			for _, g := range m[1:] {
				for _, w := range regexp.MustCompile(`[A-Za-z_$][\w$]*`).FindAllString(g, -1) {
					defined[w] = true
				}
			}
		}
		var missing []string
		for _, m := range calls.FindAllStringSubmatch(src, -1) {
			if n := m[2]; !defined[n] && !globals[n] {
				missing = append(missing, n)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s calls what it does not define: %v", f, compactSorted(missing))
		}
	}
}

func compactSorted(s []string) []string {
	var out []string
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

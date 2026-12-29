package main

import (
	"net/http/httptest"
	"strings"
	"testing"

	"poecrew/app/core"
)

// The names from the game are English until the player chooses German, whatever language the app has.
func TestItemLang(t *testing.T) {
	a := testApp(t)
	a.set.Lang = "de"
	set := func(lang string) {
		a.handleSettings(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/settings", strings.NewReader(`{"item_lang":"`+lang+`"}`)))
	}
	is := func(when, lang, name string) {
		t.Helper()
		if got := a.itemLang(); got != lang {
			t.Errorf("%s: %s, want %s", when, got, lang)
		}
		if f := findItems("göttliche", a.itemLang(), nil, nil); len(f) == 0 || f[0].Name != name {
			t.Errorf("%s: typed in German: %+v", when, f)
		}
	}
	is("nothing chosen", "en", "Divine Orb")
	set("de")
	is("German chosen", "de", "Göttliche Sphäre")
	set("fr")
	is("no such language", "de", "Göttliche Sphäre")
	if s, err := core.LoadSettings(a.settingsPath); err != nil || s.ItemLang != "de" {
		t.Errorf("kept: %q, %v", s.ItemLang, err)
	}
	set("en")
	is("English again", "en", "Divine Orb")
	if a.toolLang() != "de" {
		t.Error("the tools' own texts stay in the app's language")
	}

	x := &itemAnswer{Name: "Göttliche Sphäre", Base: "y", n: gameNames().name["divine orb"][0]}
	if en := x.in("en"); en.Name != "Divine Orb" || en.Base != "" || x.in("de") != x || x.Name != "Göttliche Sphäre" {
		t.Errorf("a copied item in the chosen language: %+v", en)
	}
}

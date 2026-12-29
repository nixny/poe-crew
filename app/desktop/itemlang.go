package main

// The language of what comes from the game: names of items, gems and passives and what they do. The app's own texts
// are in the app's language (toolLang); these names are English, because most play the game in English to follow
// guides, also with the app in German. Whoever plays in German chooses that under "Tools" (nixny, 29.12.).
func (a *app) itemLang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.itemLangNow()
}

// itemLangNow is itemLang for callers that hold a.mu.
func (a *app) itemLangNow() string {
	if a.set.ItemLang == "de" {
		return "de"
	}
	return "en"
}

// itemSample is an item as the game copies it, for everyone who wants to see an answer before playing.
var itemSample = map[string]string{
	"de": "Gegenstandsklasse: Stapelbare Währung\nSeltenheit: Währung\nGöttliche Sphäre\n--------\nStapelgröße: 3/10",
	"en": "Item Class: Stackable Currency\nRarity: Currency\nDivine Orb\n--------\nStack Size: 3/10",
}

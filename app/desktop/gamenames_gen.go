//go:build ignore

// Writes gamenames.tsv: the names of what the currency exchange trades, of the gems, the unique items (with
// the base types of those that share a name) and the ascendancies, in English and German. The names come from repoe-fork/poe2 (https://github.com/repoe-fork/poe2, MIT).
//
//	go run gamenames_gen.go <folder with en/ and de/, each with base_items, uniques and ascendancies .min.json>
//
// A line is: category, id (without "Metadata/Items/"), English, German, and for what the exchange trades and the unique
// items the place of their picture (buildart.go).
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type base struct {
	Name    string `json:"name"`
	Class   string `json:"item_class"`
	Release string `json:"release_state"`
	Look    struct {
		File string `json:"dds_file"`
	} `json:"visual_identity"`
}

func load(dir, lang, name string) map[string]base {
	b, err := os.ReadFile(filepath.Join(dir, lang, name+".min.json"))
	if err != nil {
		panic(err)
	}
	m := map[string]base{}
	if err := json.Unmarshal(b, &m); err != nil {
		panic(err)
	}
	return m
}

// category sorts an item for the price window; "" is an item the exchange does not trade.
func category(id string, v base) string {
	file := id[strings.LastIndex(id, "/")+1:]
	switch v.Class {
	case "StackableCurrency":
		switch {
		case strings.Contains(file, "Essence"):
			return "essence"
		case strings.Contains(file, "DistilledEmotion"):
			return "delirium"
		case strings.HasPrefix(file, "CurrencyJewel") && strings.Contains(file, "Quality"):
			return "breach"
		case strings.HasPrefix(file, "AbyssalBench"):
			return "abyss"
		}
		return "currency"
	case "SoulCore":
		return "rune"
	case "Omen":
		return "omen"
	case "Support Skill Gem", "UncutSkillGemStackable", "UncutReservationGemStackable", "UncutSupportGemStackable":
		return "gem"
	case "Active Skill Gem", "Meta Skill Gem":
		return "skill" // not traded; the build window names them
	case "MapFragment", "VaultKey", "PinnacleKeyStackable", "Breachstone", "AtlasCurrency", "Expedition2Logbooks", "IncubatorStackable":
		return "fragment"
	}
	return ""
}

func main() {
	dir := os.Args[1]
	var out []string
	add := func(cat, id, en, de, pic string) {
		if de == "" {
			de = en
		}
		if en == "" || strings.Contains(en, "DNT") || strings.Contains(en, "UNUSED") || strings.ContainsAny(en+de, "\t\n") {
			return
		}
		f := []string{cat, id, en, de}
		if pic = strings.TrimSuffix(strings.TrimPrefix(pic, "Art/"), ".dds"); pic != "" && cat != "skill" {
			f = append(f, pic)
		}
		out = append(out, strings.Join(f, "\t"))
	}
	en, de := load(dir, "en", "base_items"), load(dir, "de", "base_items")
	for id, v := range en {
		if c := category(id, v); c != "" && v.Release == "released" {
			add(c, strings.TrimPrefix(id, "Metadata/Items/"), v.Name, de[id].Name, v.Look.File)
		}
	}
	// Some unique items share a name; only the base type tells them apart. So the bases of their classes are needed too.
	uen, ude := load(dir, "en", "uniques"), load(dir, "de", "uniques")
	seen, shared := map[string]string{}, map[string]bool{}
	for id, v := range uen {
		add("unique", id, v.Name, ude[id].Name, v.Look.File)
		for _, name := range []string{v.Name, "de " + ude[id].Name} {
			if name == "de " { // no German name known
				continue
			}
			if other := seen[name]; other != "" {
				shared[uen[other].Class], shared[v.Class] = true, true
			}
			seen[name] = id
		}
	}
	for id, v := range en {
		if shared[v.Class] && v.Release == "released" {
			add("base", strings.TrimPrefix(id, "Metadata/Items/"), v.Name, de[id].Name, "")
		}
	}
	en, de = load(dir, "en", "ascendancies"), load(dir, "de", "ascendancies")
	for id, v := range en {
		add("ascendancy", id, v.Name, de[id].Name, "")
	}
	sort.Strings(out)
	if err := os.WriteFile("gamenames.tsv", []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		panic(err)
	}
	fmt.Println(len(out), "names")
}

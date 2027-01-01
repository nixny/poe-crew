//go:build ignore

// Writes craft.tsv: the modifiers equipment and jewels can have, with their tiers, and the kinds of items, from
// repoe-fork/poe2 (https://github.com/repoe-fork/poe2, MIT).
//
//	go run data_gen.go <folder with en/ and de/, each with mods and base_items .min.json; en/ also with mods_by_base>
//
// essences.tsv beside it says which essence, alloy or liquid emotion is sure to add what to which kinds of items (classes, or
// single ones by name); it is kept by hand.
//
// The lines: b(ase), English, German, class, tags, more or fewer
// prefixes and suffixes than others; m(odifier), id, p(refix) or s(uffix), "", d(esecrated) or
// c(rafted, only by certain means), the item
// level it needs, type, groups, tags, where it can be (the first tag the item has decides), names, German names (the
// forms parted by /), values (min:max), tags it gives the item, text in English and German (lines parted by \n), what the
// trade site calls its values (sought).
//
// The source has no chances: a modifier can be on an item or it cannot.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type mod struct {
	Domain  string `json:"domain"`
	Gen     string `json:"generation_type"`
	Name    string `json:"name"`
	Level   int    `json:"required_level"`
	Type    string `json:"type"`
	Text    string
	Groups  []string `json:"groups"`
	Tags    []string `json:"implicit_tags"`
	Adds    []string `json:"adds_tags"`
	Weights []struct {
		Tag    string
		Weight int
	} `json:"spawn_weights"`
	Stats []struct {
		ID       string
		Min, Max float64
	}
}

type base struct {
	Name    string
	Class   string   `json:"item_class"`
	Release string   `json:"release_state"`
	Tags    []string `json:"tags"`
	Fixed   []string `json:"implicits"`
}

func load[T any](dir, lang, name string) (v T) {
	b, err := os.ReadFile(filepath.Join(dir, lang, name+".min.json"))
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		panic(err)
	}
	return v
}

// classes are the kinds of items the helper knows, by their name in base_items.
var classes = map[string]string{
	"Two Hand Swords": "Two Hand Sword", "One Hand Swords": "One Hand Sword", "Rings": "Ring", "Belts": "Belt",
	"Tower Shields": "Shield", "Crest Shields": "Shield", "Targes": "Shield", "Bucklers": "Buckler", "Helmets": "Helmet", "Body Armours": "Body Armour",
	"Boots": "Boots", "Gloves": "Gloves", "Jewels": "Jewel", "Daggers": "Dagger", "One Hand Axes": "One Hand Axe",
	"Two Hand Axes": "Two Hand Axe", "One Hand Maces": "One Hand Mace", "Two Hand Maces": "Two Hand Mace",
	"Spears": "Spear", "Claws": "Claw", "Quarterstaves": "Warstaff", "Flails": "Flail", "Wands": "Wand", "Staves": "Staff",
	"Bows": "Bow", "Crossbows": "Crossbow", "Sceptres": "Sceptre", "Traps": "TrapTool", "Talismans": "Talisman",
	"Foci": "Focus", "Quivers": "Quiver", "Amulets": "Amulet",
}

var (
	link  = regexp.MustCompile(`\[(?:[^\[\]|]*\|)?([^\[\]|]*)\]`)
	forms = regexp.MustCompile(`<(?:if|elif):[A-Z]+>\{([^}]*)\}`)
)

var allows = regexp.MustCompile(`([+-]\d) (Prefix|Suffix) Modifiers? allowed`)

// allowed is how many more or fewer prefixes and suffixes a kind of item can have: "1,-1", mostly nothing.
func allowed(b base, mods map[string]mod) string {
	n := map[string]int{}
	for _, id := range b.Fixed {
		for _, m := range allows.FindAllStringSubmatch(plain(mods[id].Text), -1) {
			x, _ := strconv.Atoi(m[1])
			n[m[2]] += x
		}
	}
	if len(n) == 0 {
		return ""
	}
	return fmt.Sprintf("%d,%d", n["Prefix"], n["Suffix"])
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func plain(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(link.ReplaceAllString(s, "$1")), "\n", `\n`)
}

// german are the forms of a name: "Unerbittlicher/Unerbittliche/Unerbittliches".
func german(s string) string {
	m := forms.FindAllStringSubmatch(s, -1)
	if m == nil {
		return plain(s)
	}
	var out []string
	for _, x := range m {
		if !slices.Contains(out, x[1]) {
			out = append(out, x[1])
		}
	}
	return strings.Join(out, "/")
}

// murmur is MurmurHash2.
func murmur(b []byte, seed uint32) uint32 {
	const m = 0x5bd1e995
	h := seed ^ uint32(len(b))
	for ; len(b) >= 4; b = b[4:] {
		k := binary.LittleEndian.Uint32(b) * m
		k ^= k >> 24
		h = h*m ^ k*m
	}
	if len(b) > 0 {
		for i, c := range b {
			h ^= uint32(c) << (8 * i)
		}
		h *= m
	}
	h ^= h >> 13
	h *= m
	return h ^ h>>15
}

var (
	numbers = regexp.MustCompile(`\((-?[\d.]+)-(-?[\d.]+)\)|(?:^|[^\w.(-])(\d+(?:\.\d+)?)`)
	fewer   = regexp.MustCompile(`(?i)\b(?:reduced|less|fewer|slower)\b`)

	// The site calls these by an older name, or does not know them.
	renamed = map[string]uint32{"local_physical_damage_+%": 1509134228, "base_number_of_crossbow_bolts": 1967051901}
	unknown = []string{"AbyssModJewelPrefixMinionAreaAndLife", "AbyssModTrapKurgalSuffixTrapCooldownRecoveryRate", "ConquerorsBootsDecompose1",
		"ConquerorsGrantsSpendFrenzyChargeToTriggerBuriedBladeOnHit1", "ConquerorsGrantsTriggerBoneShrapnelOnPin1", "EssenceGrantedPassive"}
	// It has these, but not as crafted ones.
	uncrafted = []uint32{1998951374, 3984865854, 2150661403, 3523867985}
)

// sought is what the trade site calls the values of a modifier, each as number:least value:f if it can be fractured, c if
// crafted; only: it is nothing else. The number follows from the names of the game's stats, a line of the text each; checked on 31 December 2026 against
// the lists of Path of Building and Exiled Exchange 2. A line without a least value is only looked for.
func (m mod) sought(id string, only, made bool) string {
	if slices.Contains(unknown, id) || strings.Contains(id, "JewelRadius") || strings.Contains(id, "RadiusJewel") {
		return "" // of a Time-Lost jewel: the site has "Passive Skills in Radius also grant" apart, and which of them is which the files do not say
	}
	out, stats, lines := []string{}, m.Stats, strings.Split(strings.TrimSpace(link.ReplaceAllString(m.Text, "$1")), "\n")
	for _, l := range lines {
		found := numbers.FindAllStringSubmatch(l, -1)
		n := len(found)
		if len(lines) == 1 {
			n = len(stats)
		}
		if n == 0 {
			continue
		}
		if n > len(stats) {
			return "" // which is which cannot be told
		}
		var names []byte
		for _, s := range stats[:n] {
			names = binary.LittleEndian.AppendUint32(names, murmur([]byte(s.ID), 0xc58f1a7b))
		}
		hash, ok := renamed[stats[0].ID]
		if !ok || n > 1 {
			hash = murmur(names, 0x02312233)
		}
		stats = stats[n:]
		least := ""
		if len(found) == n && !fewer.MatchString(l) { // of two, "Adds 5 to 9", the site takes the middle
			sum := 0.0
			for _, f := range found {
				x, _ := strconv.ParseFloat(f[1]+f[3], 64)
				sum += x
			}
			if sum > 0 {
				least = strconv.FormatFloat(sum/float64(n), 'f', -1, 64)
			}
		}
		how := ""
		if m.Domain == "item" && !only {
			how = "f"
		}
		if made && !strings.HasPrefix(id, "Conquerors") && !slices.Contains(uncrafted, hash) {
			how += "c"
		}
		out = append(out, fmt.Sprintf("%d:%s:%s", hash, least, how))
	}
	if len(stats) > 0 {
		return ""
	}
	return strings.Join(out, ",")
}

func (m mod) on(tags []string) bool {
	for _, w := range m.Weights {
		if slices.Contains(tags, w.Tag) {
			return w.Weight > 0
		}
	}
	return false
}

func main() {
	dir := os.Args[1]
	mods, modsDe := load[map[string]mod](dir, "en", "mods"), load[map[string]mod](dir, "de", "mods")
	bases, basesDe := load[map[string]base](dir, "en", "base_items"), load[map[string]base](dir, "de", "base_items")
	by := load[map[string]map[string]struct {
		Bases []string
		Mods  map[string]map[string]map[string]int
	}](dir, "en", "mods_by_base")

	var lines []string
	used, seen, short := map[string]bool{}, map[string]string{}, map[string]bool{}
	for class := range classes {
		if by[class] == nil {
			panic("no class " + class)
		}
		for tagList, x := range by[class] {
			tags, any := strings.Split(tagList, ","), false
			for _, id := range x.Bases {
				b := bases[id]
				if b.Release != "released" || b.Name == "" || strings.Contains(b.Name, "[DNT") || class != "Jewels" && slices.Contains(b.Tags, "not_for_sale") {
					continue
				}
				short[b.Class] = true
				any = true
				de := basesDe[id].Name
				l := strings.Join([]string{"b", b.Name, plain(de), class, strings.Join(b.Tags, ","), allowed(b, mods)}, "\t")
				if old, ok := seen[b.Name]; ok {
					if old != l {
						fmt.Fprintln(os.Stderr, "two bases of one name:\n ", old, "\n ", l)
					}
					continue
				}
				seen[b.Name] = l
				lines = append(lines, l)
			}
			if !any {
				continue
			}
			listed := map[string]bool{}
			for _, gen := range []string{"prefix", "suffix"} {
				for _, tiers := range x.Mods[gen] {
					for id := range tiers {
						used[id], listed[id] = true, true
						if !mods[id].on(tags) {
							fmt.Fprintln(os.Stderr, "listed, but not by its tags:", tagList, id)
						}
					}
				}
			}
			for id, m := range mods { // the source's own list has to agree with ours
				if (m.Gen == "prefix" || m.Gen == "suffix") && m.on(tags) && !listed[id] {
					if m.Domain == "desecrated" {
						used[id] = true
					} else if m.Domain == "item" {
						fmt.Fprintln(os.Stderr, "by its tags, but not listed:", tagList, id)
					}
				}
			}
		}
	}
	// What only comes from an essence, an alloy, the Genesis Tree or a Bloodmark: to be recognised on an item.
	crafted, essence := map[string]bool{}, map[string]bool{}
	for line := range strings.Lines(string(must(os.ReadFile("essences.tsv")))) {
		if f := strings.Split(strings.TrimSpace(line), "\t"); mods[f[2]].Name == "" && mods[f[2]].Type == "" {
			panic("no modifier " + f[2])
		} else if essence[f[2]] = true; !used[f[2]] {
			crafted[f[2]] = true
		}
	}
	for id, m := range mods {
		if (m.Gen == "prefix" || m.Gen == "suffix") && !used[id] && m.Text != "" &&
			(m.Domain == "conquerors" || m.Domain == "item" && (strings.HasPrefix(id, "Alloy") || strings.HasPrefix(id, "GenesisTree"))) {
			crafted[id] = true
		}
	}
	for id := range crafted {
		used[id] = true
	}
	adds := map[string]int{}
	for id := range used {
		m, de := mods[id], modsDe[id]
		for _, t := range m.Adds {
			adds[t]++
		}
		where := []string{}
		for _, w := range m.Weights {
			where = append(where, w.Tag+":"+strconv.Itoa(w.Weight))
		}
		vals := []string{}
		for _, s := range m.Stats {
			vals = append(vals, fmt.Sprint(s.Min)+":"+fmt.Sprint(s.Max))
		}
		kind := ""
		if m.Domain == "desecrated" {
			kind = "d"
		} else if crafted[id] {
			kind = "c"
		}
		lines = append(lines, strings.Join([]string{"m", id, m.Gen[:1], kind, strconv.Itoa(m.Level), m.Type,
			strings.Join(m.Groups, ","), strings.Join(m.Tags, ","), strings.Join(where, ","), plain(m.Name), german(de.Name),
			strings.Join(vals, ","), strings.Join(m.Adds, ","), plain(m.Text), plain(de.Text),
			m.sought(id, crafted[id], crafted[id] || essence[id])}, "\t"))
	}
	fmt.Fprintln(os.Stderr, len(seen), "bases,", len(used), "modifiers, tags they add:", adds, short)
	slices.Sort(lines)
	if err := os.WriteFile("craft.tsv", []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		panic(err)
	}
}

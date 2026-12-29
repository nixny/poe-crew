//go:build ignore

// Writes buildart.tsv: what the window "Builds" needs to draw a build. The pictures of equipment and gems (only their
// place at the source) and the passive tree with its names in English and German, from repoe-fork/poe2
// (https://github.com/repoe-fork/poe2, MIT).
//
//	go run buildart_gen.go <folder with en/ and de/, each with base_items, uniques and skill_gems .min.json and the
//	passive_skill_trees/Default.min.json as tree.json, and from stat_translations passive_skill_stat_descriptions
//	.min.json as passive_stats.json and stat_descriptions.min.json as stats.json; beside them skills.json, the index of
//	the official export's pictures (assets/skills.json at the commit treeSheet in buildart.go names)>
//
// The lines: b(ase) or u(nique), English, German, picture, width, height; g(em), id, picture, colour;
// n(ode), id, x, y, kind, ascendancy, English, German, place in the sheet of pictures (x,y,width), what it does in
// English and German (lines parted by \n); e(dge), node, node, and the centre if it runs along a circle.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type item struct {
	Name    string `json:"name"`
	Class   string `json:"item_class"`
	Release string `json:"release_state"`
	Alt     bool   `json:"is_alternate_art"`
	W       int    `json:"inventory_width"`
	H       int    `json:"inventory_height"`
	Look    struct {
		File string `json:"dds_file"`
	} `json:"visual_identity"`
	Icon  string `json:"icon_dds_file"`
	Color string `json:"color"`
}

type tree struct {
	Radii  []float64 `json:"orbit_radii"`
	Per    []float64 `json:"skills_per_orbit"`
	Groups []struct {
		X, Y     float64
		Passives []struct {
			Hash        int
			Radius      int
			Pos         float64 `json:"position_clockwise"`
			Connections []int
			Splines     []int
		}
	}
	Passives map[string]struct {
		ID, Name, Ascendancy string
		Notable              bool `json:"is_notable"`
		Keystone             bool `json:"is_keystone"`
		Jewel                bool `json:"is_jewel_socket"`
		Start                bool `json:"is_ascendancy_starting_node"`
		IconOnly             bool `json:"is_icon_only"`
		Icon                 string
		Grants               string         `json:"granted_skill"`
		Stats                map[string]int `json:"stats"`
		Points               int            `json:"skill_points"`
		SetPoints            int            `json:"weapon_set_points"`
	}
}

func load[T any](dir, lang, name string) (v T) {
	b, err := os.ReadFile(filepath.Join(dir, lang, name))
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		panic(err)
	}
	return v
}

// wording is how the game says what some stats together do.
type wording struct {
	IDs    []string  `json:"ids"`
	En, De []variant // read by language below
}

type variant struct {
	Condition []struct {
		Min, Max *float64
		Negated  bool
	}
	Format   []string
	Handlers [][]string `json:"index_handlers"`
	String   string
}

func (w *wording) UnmarshalJSON(b []byte) error {
	var in struct {
		IDs             []string `json:"ids"`
		English, German []variant
	}
	err := json.Unmarshal(b, &in)
	w.IDs, w.En = in.IDs, in.English
	if w.De = in.German; w.De == nil {
		w.De = in.English
	}
	return err
}

var handlers = map[string]func(float64) float64{
	"negate": func(v float64) float64 { return -v }, "add_one": func(v float64) float64 { return v + 1 },
	"divide_by_one_hundred": func(v float64) float64 { return v / 100 }, "divide_by_ten_1dp_if_required": func(v float64) float64 { return v / 10 },
	"per_minute_to_per_second": func(v float64) float64 { return v / 60 }, "per_minute_to_per_second_2dp_if_required": func(v float64) float64 { return v / 60 },
	"milliseconds_to_seconds": func(v float64) float64 { return v / 1000 }, "milliseconds_to_seconds_2dp_if_required": func(v float64) float64 { return v / 1000 },
	"milliseconds_to_seconds_0dp": func(v float64) float64 { return math.Round(v / 1000) },
}

var tag = regexp.MustCompile(`\[(?:[^\[\]|]*\|)?([^\[\]|]*)\]`)

// say writes one wording for its values, "" if it says nothing about them.
func say(vs []variant, vals []float64, comma string) string {
	// The game's own table form ("Damage@20%") is no sentence; and one with a condition says it better than one without.
	vs = slices.DeleteFunc(slices.Clone(vs), func(v variant) bool { return strings.Contains(v.String, "@") })
	bound := func(v variant) int {
		if slices.ContainsFunc(v.Condition, func(c struct {
			Min, Max *float64
			Negated  bool
		}) bool {
			return c.Min != nil || c.Max != nil
		}) {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(vs, func(a, b variant) int { return bound(a) - bound(b) })
next:
	for _, v := range vs {
		for i, c := range v.Condition {
			if i < len(vals) && (c.Min != nil && vals[i] < *c.Min || c.Max != nil && vals[i] > *c.Max) != c.Negated {
				continue next
			}
		}
		out := v.String
		for i, val := range vals {
			if i < len(v.Handlers) {
				for _, h := range v.Handlers[i] {
					f, ok := handlers[h]
					if !ok {
						panic("handler " + h)
					}
					val = f(val)
				}
			}
			n := strings.Replace(strconv.FormatFloat(math.Round(val*100)/100, 'f', -1, 64), ".", comma, 1)
			if i < len(v.Format) && v.Format[i] == "+#" && val > 0 {
				n = "+" + n
			}
			out = strings.ReplaceAll(out, "{"+strconv.Itoa(i)+"}", n)
		}
		return strings.ReplaceAll(tag.ReplaceAllString(out, "$1"), "\n", `\n`)
	}
	return ""
}

// effect tells what a point does: every wording that speaks of one of its stats, in the order of the game's list.
func effect(ws []wording, stats map[string]int, german bool) string {
	var lines []string
	done := map[string]bool{}
	for _, w := range ws {
		vals, has := make([]float64, len(w.IDs)), false
		for i, id := range w.IDs {
			if n := stats[id]; n != 0 && !done[id] {
				vals[i], has = float64(n), true
			}
		}
		if !has {
			continue
		}
		line := ""
		if german {
			line = say(w.De, vals, ",")
		} else {
			line = say(w.En, vals, ".")
		}
		if line == "" {
			continue
		}
		for _, id := range w.IDs {
			done[id] = true
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, `\n`)
}

var worn = strings.Fields("Amulet Ring Belt Helmet Gloves Boots Quiver Shield Buckler Focus TowerShield Targe CrestShield Bow Crossbow Spear Flail Wand Staff Warstaff Sceptre Dagger Claw Talisman LifeFlask ManaFlask UtilityFlask Jewel Trap TrapTool")

func isWorn(class string) bool {
	return slices.Contains(worn, class) || class == "Body Armour" || strings.HasPrefix(class, "One Hand ") || strings.HasPrefix(class, "Two Hand ")
}

func main() {
	dir := os.Args[1]
	var out []string
	add := func(f ...string) {
		if !strings.ContainsAny(strings.Join(f, ""), "\t\n") {
			out = append(out, strings.Join(f, "\t"))
		}
	}
	pic := func(file string) string { return strings.TrimSuffix(strings.TrimPrefix(file, "Art/"), ".dds") }
	num := func(f float64) string { return strconv.Itoa(int(math.Round(f))) }
	for _, k := range [][2]string{{"b", "base_items.min.json"}, {"u", "uniques.min.json"}} {
		en, de := load[map[string]item](dir, "en", k[1]), load[map[string]item](dir, "de", k[1])
		for id, v := range en {
			if v.Name == "" || strings.Contains(v.Name, "DNT") || v.Look.File == "" || v.Alt || k[0] == "b" && (v.Release != "released" || !isWorn(v.Class)) {
				continue
			}
			n := de[id].Name
			if n == v.Name {
				n = ""
			}
			add(k[0], v.Name, n, pic(v.Look.File), strconv.Itoa(v.W), strconv.Itoa(v.H))
		}
	}
	for id, v := range load[map[string]item](dir, "en", "skill_gems.min.json") {
		if v.Icon != "" {
			add("g", strings.TrimPrefix(id, "Metadata/Items/"), pic(v.Icon), v.Color)
		}
	}
	en, de := load[tree](dir, "en", "tree.json"), load[tree](dir, "de", "tree.json")
	words := map[string][]wording{}
	for _, l := range []string{"en", "de"} {
		words[l] = append(load[[]wording](dir, l, "passive_stats.json"), load[[]wording](dir, l, "stats.json")...)
	}
	sheet := load[struct {
		Frames map[string]struct {
			Frame struct{ X, Y, W int }
		}
	}](dir, "", "skills.json")
	place := map[string]string{}
	for name, f := range sheet.Frames {
		_, icon, _ := strings.Cut(name, ":")
		if f.Frame.W > 0 && (place[icon] == "" || !strings.HasPrefix(name, "normal")) { // the larger one, if it is there twice
			place[icon] = fmt.Sprintf("%d,%d,%d", f.Frame.X, f.Frame.Y, f.Frame.W)
		}
	}
	grants := map[string]map[string]item{"en": load[map[string]item](dir, "en", "base_items.min.json"), "de": load[map[string]item](dir, "de", "base_items.min.json")}
	type spot struct {
		id     string
		x, y   float64
		gx, gy float64
		group  int
		radius int
	}
	at := map[int]spot{}
	for name, g := range en.Groups {
		for _, p := range g.Passives {
			n, ok := en.Passives[strconv.Itoa(p.Hash)]
			if !ok || n.ID == "" || n.IconOnly || strings.Contains(n.Name, "DNT") || n.Name == "" && n.Ascendancy == "" {
				continue
			}
			a := 2 * math.Pi * p.Pos / en.Per[p.Radius]
			s := spot{n.ID, g.X + en.Radii[p.Radius]*math.Sin(a), g.Y - en.Radii[p.Radius]*math.Cos(a), g.X, g.Y, name, p.Radius}
			at[p.Hash] = s
			kind := ""
			switch {
			case n.Keystone:
				kind = "k"
			case n.Start:
				kind = "a"
			case n.Jewel:
				kind = "j"
			case n.Notable:
				kind = "n"
			}
			dn := tag.ReplaceAllString(de.Passives[strconv.Itoa(p.Hash)].Name, "$1")
			n.Name = tag.ReplaceAllString(n.Name, "$1")
			if dn == n.Name {
				dn = ""
			}
			does, tut := effect(words["en"], n.Stats, false), effect(words["de"], n.Stats, true)
			more := func(e, d string) {
				does, tut = strings.TrimPrefix(does+`\n`+e, `\n`), strings.TrimPrefix(tut+`\n`+d, `\n`)
			}
			if p := n.Points; p == 1 {
				more("Grants 1 Passive Skill Point", "Gewährt 1 passiven Fertigkeitspunkt")
			} else if p > 1 {
				more(fmt.Sprintf("Grants %d Passive Skill Points", p), fmt.Sprintf("Gewährt %d passive Fertigkeitspunkte", p))
			}
			if p := n.SetPoints; p > 0 {
				more(fmt.Sprintf("%d Passive Skill Points become Weapon Set Skill Points", p), fmt.Sprintf("%d passive Fertigkeitspunkte werden zu Punkten für Waffensätze", p))
			}
			if g := grants["en"][n.Grants].Name; g != "" {
				more("Grants Skill: "+g, "Gewährt Fertigkeit: "+grants["de"][n.Grants].Name)
			}
			if strings.Contains(does, "DNT") { // not in the game
				does, tut = "", ""
			}
			if tut == does {
				tut = ""
			}
			add("n", n.ID, num(s.x), num(s.y), kind, n.Ascendancy, n.Name, dn, place[strings.TrimSuffix(n.Icon, ".dds")+".png"], does, tut)
		}
	}
	for _, g := range en.Groups {
		for _, p := range g.Passives {
			for i, to := range p.Connections {
				a, ok1 := at[p.Hash]
				b, ok2 := at[to]
				if !ok1 || !ok2 || en.Passives[strconv.Itoa(p.Hash)].Ascendancy != en.Passives[strconv.Itoa(to)].Ascendancy {
					continue
				}
				f := []string{"e", a.id, b.id}
				if r := int(math.Abs(float64(p.Splines[i]))); r != 0 && r < len(en.Radii) {
					// On a circle of that orbit's radius through both; the sign tells the side of its centre.
					dx, dy := b.x-a.x, b.y-a.y
					if d := math.Hypot(dx, dy); d > 0 && d < 2*en.Radii[r] {
						h := math.Sqrt(en.Radii[r]*en.Radii[r]-d*d/4) / d
						if p.Splines[i] > 0 {
							h = -h
						}
						f = append(f, num((a.x+b.x)/2-dy*h), num((a.y+b.y)/2+dx*h))
					}
				} else if a.group == b.group && a.radius == b.radius && a.radius > 0 {
					f = append(f, num(a.gx), num(a.gy))
				}
				add(f...)
			}
		}
	}
	sort.Strings(out)
	out = slices.Compact(out)
	if err := os.WriteFile("buildart.tsv", []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		panic(err)
	}
	fmt.Println(len(out), "lines")
}

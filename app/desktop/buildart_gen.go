//go:build ignore

// Writes buildart.tsv: what the window "Builds" needs to draw a build. The pictures of equipment and gems (only their
// place at the source) and the passive tree with its names in English and German, from repoe-fork/poe2
// (https://github.com/repoe-fork/poe2, MIT).
//
//	go run buildart_gen.go <folder with en/ and de/, each with base_items, uniques and skill_gems .min.json and the
//	passive_skill_trees/Default.min.json as tree.json>
//
// The lines: b(ase) or u(nique), English, German, picture, width, height; g(em), id, picture, colour;
// n(ode), id, x, y, kind, ascendancy, English, German; e(dge), node, node, and the centre if it runs along a circle.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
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
			if !ok || n.ID == "" || n.IconOnly || n.Name == "" && n.Ascendancy == "" {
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
			dn := de.Passives[strconv.Itoa(p.Hash)].Name
			if dn == n.Name {
				dn = ""
			}
			add("n", n.ID, num(s.x), num(s.y), kind, n.Ascendancy, n.Name, dn)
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

package craft

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const ringEN = `Item Class: Rings
Rarity: Rare
Dread Loop
Sapphire Ring
--------
Requires: Level 48
--------
Item Level: 73
--------
{ Implicit Modifier — Elemental, Cold, Resistance }
+25(20-30)% to Cold Resistance
--------
{ Prefix Modifier "Stout" (Tier: 4) — Life }
+70(60-79) to maximum Life
{ Fractured Suffix Modifier "of the Maelstrom" (Tier: 3) — Elemental, Lightning, Resistance }
+31(31-35)% to Lightning Resistance
{ Desecrated Suffix Modifier "of Talent" (Tier: 5) — Caster, Speed }
12(9-12)% increased Cast Speed
--------
Fractured Item
--------
Note: ~b/o 5 exalted
`

const robeDE = "Gegenstandsklasse: Körperrüstungen\r\nSeltenheit: Selten\r\nDüsteres Hemd\r\nAnachoret-Gewandung\r\n--------\r\n" +
	"Ausweichwert: 161 (augmented)\r\n--------\r\nErfordert: Stufe 33, 31 Ges , 31 Int\r\n--------\r\nFassungen: S S \r\n--------\r\n" +
	"Gegenstandsstufe: 34\r\n--------\r\n+24% zu Blitzwiderstand (rune)\r\n--------\r\n" +
	"{ Brüchig Präfix-Modifikator \"Stämmige\" (Level: 9) — Leben }\r\n+65(60-79) zu maximalem Leben\r\n" +
	"{ Suffix-Modifikator \"der Windbö\" (Level: 7) — Elementar, Blitz, Widerstand }\r\n+13(11-15)% zu Blitzwiderstand\r\n" +
	"{ Angefertigt Suffix-Modifikator \"des Salamanders\" (Level: 7) — Elementar, Feuer, Widerstand }\r\n+12(11-15)% zu Feuerwiderstand\r\n" +
	"--------\r\nBrüchiger Gegenstand\r\n"

func ids(f *Found) string {
	var out []string
	for _, l := range f.Lines {
		s := l.ID
		for _, x := range []struct {
			on bool
			s  string
		}{{l.Fractured, "!"}, {l.Made, "+"}, {l.Dark, "~"}} {
			if x.on {
				s += x.s
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestRead(t *testing.T) {
	f, err := Read(ringEN)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(f); got != "IncreasedLife5 LightningResist6! CastSpeedJewellery1~" || f.Base.En != "Sapphire Ring" || f.Level != 73 || f.Rarity != Rare || f.Name != "Dread Loop" {
		t.Errorf("%s: %+v", got, f)
	}
	if p, s := f.Free(); p != 2 || s != 1 {
		t.Errorf("free: %d, %d", p, s)
	}
	l := f.Lines[0]
	if l.Tier != 4 || l.Of != 8 || l.Next == nil || l.Next.ID != "IncreasedLife6" || l.Text[0] != "+70 to maximum Life" {
		t.Errorf("%+v", l)
	}
	near(t, "roll", l.Roll, 10.0/19, 1e-9)

	if f, err = Read(robeDE); err != nil {
		t.Fatal(err)
	}
	if got := ids(f); got != "IncreasedLife5! LightningResist2 FireResist2+" || f.Base.En != "Anchorite Garb" || f.Level != 34 {
		t.Errorf("%s: %+v", got, f)
	}
	if l := f.Lines[0]; l.Tier != 9 || l.Of != 13 { // the game says the same tier
		t.Errorf("%+v", l)
	}
}

func TestReadOthers(t *testing.T) {
	magic := "Item Class: Rings\nRarity: Magic\nTempered Topaz Ring of the Rainbow\n--------\nItem Level: 82\n--------\n" +
		"{ Prefix Modifier \"Tempered\" (Tier: 2) — Damage, Physical, Attack }\nAdds 15(10-15) to 23(18-26) Physical Damage to Attacks\n"
	f, err := Read(magic)
	if err != nil || f.Base.En != "Topaz Ring" || f.Rarity != Magic || ids(f) != "AddedPhysicalDamage8" {
		t.Errorf("%v %+v", err, f)
	}
	for text, want := range map[string]error{
		"hello": ErrNoItem,
		"Item Class: Stackable Currency\nRarity: Currency\nChaos Orb\n--------\nStack Size: 3/20":                                   ErrBase,
		"Item Class: Rings\nRarity: Unique\nX\nSapphire Ring\n--------\nItem Level: 80":                                             ErrUnique,
		"Item Class: Wands\nRarity: Rare\nVolatile Wand\n--------\nItem Level: 69\n--------\nUnidentified (Tier 4)":                 ErrUnknown,
		"Item Class: Rings\nRarity: Rare\nX Y\nSapphire Ring\n--------\nItem Level: 80\n--------\n+30% to Fire Resistance":          ErrShort,
		"Gegenstandsklasse: Ringe\nSeltenheit: Selten\nSaphirring\n--------\nGegenstandsstufe: 69\n--------\nNicht identifiziert\n": ErrUnknown,
	} {
		if _, err := Read(text); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", text, err, want)
		}
	}
	for text, want := range map[string]string{ // for a higher level, or another character
		"Rarity: Rare\nYou cannot use this item. Its stats will be ignored\n--------\nSol Trail\nSekhema Sandals\n--------\nItem Level: 80":                                                            "Sekhema Sandals",
		"Gegenstandsklasse: Ringe\nSeltenheit: Selten\nDu kannst diesen Gegenstand nicht benutzen. Seine Werte werden ignoriert\n--------\nUnheil Schlinge\nRubinring\n--------\nGegenstandsstufe: 80": "Ruby Ring",
	} {
		if f, err := Read(text); err != nil && !errors.Is(err, ErrUnknown) || f == nil || f.Base.En != want || f.Level != 80 {
			t.Errorf("cannot be used: %v %+v", err, f)
		}
	}
	stuck, err := Read(ringEN + "--------\nCorrupted\n")
	if err != nil || stuck.Stuck != "corrupted" {
		t.Errorf("%v %+v", err, stuck)
	}
	// Hidden at the Well of Souls, and a modifier the lists do not know: both take their place.
	odd, err := Read("Item Class: Rings\nRarity: Rare\nX Y\nSapphire Ring\n--------\nItem Level: 80\n--------\n{ Suffix Modifier \"of the Veil\" }\nDesecrated Suffix\n" +
		"{ Prefix Modifier \"Of Old\" (Tier: 2) — Life }\nGrants 5(3-9) Wishes\n")
	if err != nil || ids(odd) != "?~ ?" {
		t.Fatalf("%v %+v", err, odd)
	}
	if p, s := odd.Free(); p != 2 || s != 2 {
		t.Errorf("free: %d, %d", p, s)
	}
}

// Every modifier is found again from the text the game would write, in both languages, on an item that can have it.
func TestReadAll(t *testing.T) {
	bad, all := 0, 0
	for _, name := range []string{"Sapphire Ring", "Gemini Bow", "Anchorite Garb", "Emerald", "Druidic Staff", "Lunar Amulet"} {
		b := FindBase(name)
		if b == nil {
			t.Fatal(name)
		}
		for _, m := range b.Of() {
			tier := 0
			if tiers := b.Tiers(m); len(tiers) > 0 {
				tier = slices.Index(tiers, m) + 1
			}
			for de, text := range map[bool][]string{false: m.En, true: m.De} {
				kind, name := "Prefix Modifier", m.Name
				if m.Suffix {
					kind = "Suffix Modifier"
				}
				if m.Desecrated {
					kind = "Desecrated " + kind
				}
				if de && len(m.NameDe) > 0 {
					name = m.NameDe[0]
				}
				all++
				if l := b.line(kind, name, tier, text, 100); l.ID != m.ID {
					bad++
					t.Logf("%s, %s: %s read as %s", b.En, name, m.ID, l.ID)
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d of %d modifiers not found again", bad, all)
	}
}

// What once was read wrongly.
func TestReadTraps(t *testing.T) {
	item := func(class, rarity, name, rest string) string {
		return "Item Class: " + class + "\nRarity: " + rarity + "\n" + name + "\n--------\nItem Level: 80\n--------\n" + rest
	}
	for _, c := range []struct {
		text, base, mods string
		err              error
	}{
		{item("Jewels", "Rare", "X Y\nTime-Lost Ruby", "{ Prefix Modifier \"Flaming\" (Tier: 1) }\nSmall Passive Skills in Radius also grant 2(1-2)% increased Fire Damage"), "Time-Lost Ruby", "JewelRadiusFireDamage", nil},
		{item("Jewels", "Rare", "X Y\nTime-Lost Ruby", "{ Crafted Prefix Modifier \"Anger\" }\nIncreases and Reductions to\n Cold and Lightning Damage in Radius are transformed to apply to Fire Damage"), "Time-Lost Ruby", "JewelRadiusIncLightningColdToFire+", nil},
		{item("Jewels", "Rare", "X Y\nEmerald", "{ Crafted Fractured Prefix Modifier \"Delirious\" }\n+1 Suffix Modifier allowed"), "Emerald", "CraftedJewelAdditionalSuffixAllowed!+", nil},
		{item("Charms", "Magic", "Analyst's Ruby Charm", "{ Prefix Modifier \"Analyst's\" (Tier: 1) }\n21(20-25)% increased Charges gained"), "", "", ErrBase},
		{item("Rings", "Magic", "Sapphire Ring", "{ Implicit Modifier — Elemental, Cold, Resistance }\n+25(20-30)% to Cold Resistance"), "Sapphire Ring", "", nil},
		{item("Rings", "Rare", "X Y\nGold Ring", "+68 to maximum Life\n+30 to Intelligence"), "", "", ErrShort},
		{item("One Hand Maces", "Magic", "Heavy Crown Mace of Menace", "{ Prefix Modifier \"Heavy\" (Tier: 8) }\n45(40-49)% increased Physical Damage\n{ Suffix Modifier \"of Menace\" (Tier: 6) }\n15(10-16)% increased Critical Hit Chance"),
			"Crown Mace", "LocalIncreasedPhysicalDamagePercent1 LocalIncreasedCriticalStrikeChance1", nil},
		{"Gegenstandsklasse: Einhandschwerter\nSeltenheit: Magisch\nRasiermesserscharfes Messer\n--------\nGegenstandsstufe: 80", "Messer", "", nil},
		{item("Two Hand Maces", "Rare", "X Y\nAberrant Sledge", "{ Crafted Suffix Modifier \"of the Essence\" }\n+3 to Level of all Attack Skills"), "Aberrant Sledge", "EssenceAttackSkillLevel2H1+", nil},
		{item("Body Armours", "Rare", "X Y\nSacramental Robe", "{ Crafted Prefix Modifier \"Essence's\" }\nAllocates Paragon"), "Sacramental Robe", "EssenceGrantedPassive+", nil},
		{item("Belts", "Rare", "X Y\nHeavy Belt", "{ Fractured Suffix Modifier \"of Blood\" }\nLegacy of Ruby Flask"), "Heavy Belt", "ConquerorsBeltMagebloodLegacy1!", nil},
		{item("Rings", "Rare", "X Y\nSapphire Ring", "{ Prefix Modifier \"Stout\" (Tier: 4) }\n"+strings.Repeat("1(", 1<<20)), "", "", ErrNoItem},
		{item("Rings", "Rare", "X Y\nSapphire Ring", "{ Prefix Modifier \"Stout\" (Tier: 4) }\n"+strings.Repeat("1(", 7<<10)), "Sapphire Ring", "IncreasedLife5", nil}, // at once
		{item("Rings", "Rare", "X Y\nSapphire Ring", strings.Repeat("{ Prefix Modifier \"Stout\" (Tier: 4) }\n+80 to maximum Life\n", 15)), "", "", ErrNoItem},         // several items in one text
	} {
		f, err := Read(c.text)
		switch name := strings.Split(c.text, "\n")[2]; {
		case !errors.Is(err, c.err):
			t.Errorf("%s: %v, want %v", name, err, c.err)
		case err == nil && (f.Base.En != c.base && f.Base.De != c.base || ids(f) != c.mods):
			t.Errorf("%s: %s %s", name, f.Base.En, ids(f))
		}
	}
	f, err := Read(item("Rings", "Rare", "X Y\nSapphire Ring", "{ Desecrated Suffix Modifier }\nDesecrated Suffix"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = (&Ask{Item: &f.Item, Goals: []Goal{{Mod: mod(t, "IncreasedLife7")}}, Price: testPrice}).Ways(); !errors.Is(err, ErrHidden) {
		t.Errorf("a hidden modifier: %v", err)
	}
}

// What stands in the way of the goals: a lower tier of one, and what takes the last place of its side.
func TestInTheWay(t *testing.T) {
	head := "Item Class: Boots\nRarity: Rare\nSol Trail\nSekhema Sandals\n--------\nItem Level: 82\n--------\n"
	life := "{ Prefix Modifier \"Robust\" (Tier: 4) — Life }\n+92(85-99) to maximum Life\n"
	fire := "{ Suffix Modifier \"of Magma\" (Tier: 2) — Elemental, Fire, Resistance }\n+38(36-40)% to Fire Resistance\n"
	cold := "{ Suffix Modifier \"of the Penguin\" (Tier: 7) — Elemental, Cold, Resistance }\n+12(11-15)% to Cold Resistance\n"
	for _, c := range []struct {
		name, text string
		goals      []string
		want       []bool
	}{
		{"room for all", life + fire, []string{"MovementVelocity5", "FireResist5"}, []bool{false, false}},
		{"a lower tier", life + fire + cold, []string{"FireResist5", "ColdResist5"}, []bool{false, false, true}},
		{"the last place", life + fire, []string{"ColdResist5", "LightningResist5", "ChaosResist4"}, []bool{false, true}},
		{"no goals", life + fire, nil, []bool{false, false}},
	} {
		f, err := Read(head + c.text)
		if err != nil {
			t.Fatal(c.name, err)
		}
		var goals []Goal
		for _, id := range c.goals {
			goals = append(goals, Goal{Mod: mod(t, id)})
		}
		if got := f.InTheWay(goals); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

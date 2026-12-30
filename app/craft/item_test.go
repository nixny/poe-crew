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

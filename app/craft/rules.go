package craft

import (
	_ "embed"
	"slices"
	"strings"
	"sync"
)

// The rules of version 1.0.1. The texts of the currencies and of the glossary come with the game's data ("Added random
// Modifiers are at least this level or higher …"); the numbers they leave out are on the items themselves in the game.
// Where every rule is from, and which ones are not certain: RULES.md.

const cur = "Metadata/Items/Currency/"

// orb is a currency with the least level of the modifiers it adds. The item has to have that level too.
type orb struct {
	id    string
	level int
	most  int // the highest item level it can be used on; 0: any
}

var (
	transmutes = []orb{{cur + "CurrencyUpgradeToMagic", 0, 0}, {cur + "CurrencyUpgradeToMagic2", 44, 0}, {cur + "CurrencyUpgradeToMagic3", 70, 0}}
	augments   = []orb{{cur + "CurrencyAddModToMagic", 0, 0}, {cur + "CurrencyAddModToMagic2", 44, 0}, {cur + "CurrencyAddModToMagic3", 70, 0}}
	regals     = []orb{{cur + "CurrencyUpgradeMagicToRare", 0, 0}, {cur + "CurrencyUpgradeMagicToRare2", 35, 0}, {cur + "CurrencyUpgradeMagicToRare3", 50, 0}}
	exalts     = []orb{{cur + "CurrencyAddModToRare", 0, 0}, {cur + "CurrencyAddModToRare2", 35, 0}, {cur + "CurrencyAddModToRare3", 50, 0}}
	chaoses    = []orb{{cur + "CurrencyRerollRare", 0, 0}, {cur + "CurrencyRerollRare2", 35, 0}, {cur + "CurrencyRerollRare3", 50, 0}}

	bones = map[string][]orb{
		"weapon":    {{cur + "AbyssalBenchTicketWeaponLow", 0, 64}, {cur + "AbyssalBenchTicketWeapon", 0, 0}, {cur + "AbyssalBenchTicketWeaponHigh", 40, 0}},
		"armour":    {{cur + "AbyssalBenchTicketArmourLow", 0, 64}, {cur + "AbyssalBenchTicketArmour", 0, 0}, {cur + "AbyssalBenchTicketArmourHigh", 40, 0}},
		"jewellery": {{cur + "AbyssalBenchTicketJewelleryLow", 0, 64}, {cur + "AbyssalBenchTicketJewellery", 0, 0}, {cur + "AbyssalBenchTicketJewelleryHigh", 40, 0}},
		// Jewels: each time there is a growing chance that the jewel is destroyed, and nobody says how big. Left out.
	}
	// Forgemarks take the place of modifiers of the player's choice and become random fractured ones. For belts it is the
	// armours' material.
	marks = map[string][]orb{
		"weapon":    {{cur + "ConquerorsReforgeWeaponLow", 0, 64}, {cur + "ConquerorsReforgeWeapon", 35, 0}, {cur + "ConquerorsReforgeWeaponHigh", 50, 0}},
		"armour":    {{cur + "ConquerorsReforgeArmourLow", 0, 64}, {cur + "ConquerorsReforgeArmour", 35, 0}, {cur + "ConquerorsReforgeArmourHigh", 50, 0}},
		"jewellery": {{cur + "ConquerorsReforgeJewelleryLow", 0, 64}, {cur + "ConquerorsReforgeJewellery", 35, 0}, {cur + "ConquerorsReforgeJewelleryHigh", 50, 0}},
		"jewel":     {{cur + "ConquerorsReforgeJewel", 0, 0}},
	}

	omenExalt   = [2]string{cur + "OmenOnExaltAddPrefixes", cur + "OmenOnExaltAddSuffixes"}
	omenChaos   = [2]string{cur + "OmenOnChaosPrefix", cur + "OmenOnChaosSuffix"}
	omenAnnul   = [2]string{cur + "OmenOnAnnulRemovePrefixes", cur + "OmenOnAnnulRemoveSuffixes"}
	omenEssence = [2]string{cur + "OmenOnPerfectEssencePrefix", cur + "OmenOnPerfectEssenceSuffix"}
	omenBone    = [2]string{cur + "OmenOnAbyssAddPrefixes", cur + "OmenOnAbyssAddSuffixes"}
	// Weapons and jewellery only: the exclusive modifier is one of this lord's.
	omenLord = map[string]string{"ulaman_mod": cur + "OmenOnAbyssGuarenteeLichTypeMod1",
		"amanamu_mod": cur + "OmenOnAbyssGuarenteeLichTypeMod2", "kurgal_mod": cur + "OmenOnAbyssGuarenteeLichTypeMod3"}
)

const (
	idAlchemy     = cur + "CurrencyUpgradeToRare"
	idAnnul       = cur + "CurrencyRemoveMod"
	idFracture    = cur + "CurrencyFractureRare"
	idWhittling   = cur + "OmenOnChaosLowestLevelMod"
	idExaltTwo    = cur + "OmenOnExaltAddTwoMods"
	idEchoes      = cur + "OmenOnAbyssRerollOptions"
	omenAnnulDark = cur + "OmenOnAnnulRemoveAbyssMod"
)

// OmenDoes says in a word what an omen changes: "prefix" and "suffix": only this side; "two": two at once; "low": the
// modifier with the lowest level goes; "echo": three others can be shown once; "dark": only the desecrated one goes;
// "lord": the exclusive modifier is one of a certain lord's. "": it is none.
func OmenDoes(id string) string {
	for _, o := range [][2]string{omenExalt, omenChaos, omenAnnul, omenEssence, omenBone} {
		if id == o[prefix] {
			return "prefix"
		} else if id == o[suffix] {
			return "suffix"
		}
	}
	for _, o := range omenLord {
		if id == o {
			return "lord"
		}
	}
	return map[string]string{idWhittling: "low", idExaltTwo: "two", idEchoes: "echo", omenAnnulDark: "dark"}[id]
}

// kind is which of the materials made for some kinds of items this one takes.
func (b *Base) kind() string {
	switch b.Class {
	case "Rings", "Amulets":
		return "jewellery"
	case "Jewels":
		return "jewel"
	case "Belts", "Helmets", "Body Armours", "Gloves", "Boots", "Tower Shields", "Crest Shields", "Targes", "Bucklers", "Foci":
		return "armour"
	}
	return "weapon"
}

func (b *Base) weapon() bool { return b.kind() == "weapon" && b.Class != "Quivers" }

// boneKind is kind for the bones: there a belt is jewellery.
func (b *Base) boneKind() string {
	if b.Class == "Belts" {
		return "jewellery"
	}
	return b.kind()
}

//go:embed essences.tsv
var essenceTSV string

// essence is what an essence is sure to add to some kinds of items.
type essence struct {
	id      string
	mods    []*Mod // one of these
	swaps   bool   // used on a rare item: it takes a modifier away first
	locks   bool   // what it adds is fractured
	classes string
}

var essences = sync.OnceValue(func() (out []*essence) {
	for line := range strings.Lines(essenceTSV) {
		f := strings.Split(strings.TrimSpace(line), "\t")
		if len(f) != 3 || lists().byID[f[2]] == nil {
			continue
		}
		m := lists().byID[f[2]]
		if n := len(out); n > 0 && out[n-1].id == cur+f[0] && out[n-1].classes == f[1] { // one of several
			out[n-1].mods = append(out[n-1].mods, m)
			continue
		}
		out = append(out, &essence{id: cur + f[0], mods: []*Mod{m}, classes: f[1],
			swaps: strings.HasPrefix(f[0], "CurrencyPerfect") || strings.HasPrefix(f[0], "CurrencyCorrupted") || strings.HasPrefix(f[0], "CurrencyConquerors"),
			locks: f[0] == "CurrencyCorruptedEssenceBreach"})
	}
	return out
})

// Essences are what this kind of item can get from essences: which essence, and what it adds. Of several modifiers it is
// one the base can have by chance too ("Armour, Evasion or Energy Shield"), or one of all if there is none such.
func (b *Base) essences() (out []essence) {
	for _, e := range essences() {
		if !slices.Contains(strings.Split(e.classes, ","), b.Class) {
			continue
		}
		x := *e
		if len(e.mods) > 1 {
			fit := slices.DeleteFunc(slices.Clone(e.mods), func(m *Mod) bool { return !m.fits(b.Tags) })
			if len(fit) > 0 {
				x.mods = fit
			}
		}
		out = append(out, x)
	}
	return out
}

// From are the essences that can add this modifier to an item of this kind. swaps: they need a rare one.
func (b *Base) From(m *Mod) (ids []string, swaps bool) {
	for _, e := range b.essences() {
		if slices.Contains(e.mods, m) {
			ids, swaps = append(ids, e.id), e.swaps
		}
	}
	return ids, swaps
}

// Can says whether an item of this kind can have the modifier, by chance or from an essence.
func (b *Base) Can(m *Mod) bool {
	return !m.Crafted && m.fits(b.Tags) ||
		slices.ContainsFunc(b.essences(), func(e essence) bool { return slices.Contains(e.mods, m) })
}

// essences are those that can add one of the goals.
func (q *Ask) essences(b *bench) []essence {
	return slices.DeleteFunc(q.Item.Base.essences(), func(e essence) bool {
		return !slices.ContainsFunc(e.mods, func(m *Mod) bool {
			return m.Level <= q.Item.Level && slices.ContainsFunc(b.goals, func(g Goal) bool { return g.Reached(m) })
		})
	})
}

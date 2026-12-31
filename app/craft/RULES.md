# What the crafting helper knows, and from where

State: game version 1.0.1, 30 December 2026. How sure each rule is: **game** = the game's own texts (glossary and item
descriptions in its files) or an official patch note; **wiki** = poe2wiki or poe2db, not contradicted; **players** =
measured or reported by players; **assumed** = nobody says, this is what the calculation takes for granted.

## Reading an item

| Rule | Sure | Source |
|---|---|---|
| Ctrl+C over an item always copies the detailed text with kind, name and tier of every modifier | game | [0.5.0](https://www.pathofexile.com/forum/view-thread/3932540) |
| Tier 1 is the best | game | [0.2.1](https://www.pathofexile.com/forum/view-thread/3787044) |
| The tier's number follows from the data: all tiers this kind of item can have, highest level first | checked: 50 of 50 copied modifiers | own check |
| German writes the tier as "(Level: 9)"; prefixes change with the item's gender | players | copied items |
| An item from somebody's offer in the game's trade window copies without any modifier's kind: it cannot be read | players | copied items |
| On the Mac it is Control+C, not Command+C | players, to be tried | [Sidekick](https://github.com/Sidekick-Poe/Sidekick/pull/1485) |

## Places

| Rule | Sure |
|---|---|
| Magic: 1 prefix, 1 suffix. Rare: 3 and 3 | game |
| Rare jewel: 2 and 2 | wiki |
| "+1 Prefix Modifier allowed" and the like move the limit of that item (13 rings and amulets, some runes and jewels) | game |
| Never two modifiers of one group, whatever they come from | game's files |
| Both sides free: all prefixes and suffixes are in one pot, not first a coin for the side | players: 91 prefixes in 220 throws; a coin would give 110, one pot 102 |
| A fractured modifier can be neither removed nor changed | game |
| One crafted modifier at most, one desecrated at most | game |
| Corrupted, mirrored, sanctified: no crafting | game |

## Currencies

| Rule | Sure |
|---|---|
| Minimum modifier level: Greater Transmutation and Augmentation 44, Perfect 70; Greater Regal, Exalted, Chaos 35, Perfect 50 | game, [0.5.0](https://www.pathofexile.com/forum/view-thread/3932540) |
| A kind of modifier with no tier that high stays in the pot with its best tier; the item's level has to reach the minimum | game |
| Chaos: one modifier goes at random, then one comes on any side with room | game; that all are equally likely to go: assumed |
| Omens for a side; Greater Exaltation needs two free places | game |
| Whittling takes the modifier with the lowest level | game; only offered for the item as it was copied, whose levels are known. For later ones it could only be guessed, and those guesses made ways look half as dear as they are |
| Alchemy: a normal or magic item becomes a rare one with four new modifiers, what a magic one had is lost | game |
| Some modifiers keep others away with a tag they give the item: fire skill levels and Freeze on one wand | game's data |
| Essence of the Breach: what it adds is fractured | game |
| Fracturing Orb: one of at least four modifiers, desecrated ones do not count | game; any with the same chance: assumed |
| Lesser to Greater Essences: magic item becomes rare, keeps its modifiers, gets one certain one, which is crafted | game |
| Perfect and corrupted essences: rare item, one goes at random, one certain one comes; on a full side one of that side goes | game; the last part: players |
| An essence on an item that has a crafted modifier, or one of the same group, does nothing | players |
| Whether a low item level stops an essence: sources disagree; the helper takes it that it does | assumed |
| Bones: one hidden modifier, at the Well of Souls one of three is chosen. One of them is an exclusive one, if there are any | wiki, [players](https://github.com/Dboire9/POE2_HTC/blob/main/docs/validation.md): 0/170/30/0 in 200 |
| Gnawed bones up to item level 64; Ancient bones from modifier level 40 | wiki |
| A modifier not yet revealed at the Well of Souls: the helper asks to reveal it first | game |
| Omen of Abyssal Echoes shows three others once; whether the first three can still be taken then is not known, so the helper only counts on it if none of them was wanted | game / assumed |
| Forgemarks take the place of modifiers of one's choice and become random fractured ones, once per item | game; that they stay on their side: assumed |

Used for up to three goals: all of it. With four, Forgemarks are left out, with five and six the Fracturing Orb too: they
multiply the calculation by thirteen and save nothing if a new plain item is cheap, up to a fifth if it costs 200 exalted
orbs.

Left out on purpose: what cannot be had any more (Homogenising, Coronation, Greater Annulment and Alchemy omens,
Recombinator); Alloys and Bloodmarks (which modifier on which item is not in the files); Catalysing Exaltation (how much
it helps is measured very differently); Preserved Cranium on jewels (may destroy them, the chance is not known);
Hinekora's Lock; everything that corrupts.

## Chances

Grinding Gear Games does not publish how likely a modifier is. In the files for equipment it is only "can" or "cannot".
Two sites have weights measured by players; whose they are and whether others may use them is not clear, so none of them
are in here. See `Guess` in pool.go for what the helper does instead, and why: three answers, from "every tier equally
likely" to "the best two tiers are rare". Compared with those measured weights, about four of five cases lie between them.

Never call these numbers exact, and never the outer ones limits.

Of modifiers that a rune unlocks (Soul, Marksman, Decay, Berserking, Chronomancy, Destruction) not even the size of the
chance is known: the helper does not offer them.

Modifiers nobody asked for are weighted by the middle guess as well (since 2.1.1), rare tiers included.

## The simulator

It clicks by the same rules, on one real item after another (`play.go`). `TestPlayOdds` counts for every currency and omen what
comes and goes against the chance that is shown; `TestGuide` plays the ways to their end. A click is judged by what the whole
way costs on average if one begins with it, never by what came of it: that is told apart as luck.

## GGG's rules for programs

[Developer docs](https://www.pathofexile.com/developer/docs): the clipboard may be read once for each key the player
presses, and the player has to know what for. Nothing is said for or against crafting helpers. The helper reads what the
game itself has copied; it sends the game no keys and no clicks.

## How far the numbers can be trusted

`TestAgainstRealItems` crafts some 40,000 real items to the end, three million clicks, and counts what comes out: averages, chances and
shares of the steps agree within about 3%.

A second program, written without looking at this one, played the ways click by click with the real modifiers. Rings,
belts, boots, bows, swords and wands came out within about 4%, ways that lean on hidden modifiers from the Well of Souls
up to 12% cheaper than said here. All that is less than what nobody knows, how rare the best tiers are: the three guesses
lie much further apart.

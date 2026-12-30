package main

// The overlay's keys can be chosen by the player (wish from the Mac test, 21.12., as in version 1): "show"
// (overlay on/off), "sound" (sound on/off), "menu" (the overlay menu), "item" (the card of the copied item),
// "glance" (the quick look at build and prices), "craft" (hands the copied item to the window "Crafting", or gives the pinned card its keys back, itemcard.go). A key is written "Ctrl+Alt+Shift+Cmd+K":
// modifiers in that order, then a letter, a digit, F1 to F24 or one of soloKeys. Cmd exists on the Mac only. Not set means the
// system's default.

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

// hotkeyNames are the overlay's keys, in the order of their ids (hotkeyShowID …).
var hotkeyNames = []string{"show", "sound", "menu", "item", "glance", "craft"}

// hotkey is one key with its modifiers.
type hotkey struct {
	Ctrl, Alt, Shift, Cmd bool
	Key                   string // "A"–"Z", "0"–"9", "F1"–"F24", soloKeys
}

// soloKeys may stand alone, like the F-keys (nixny, 29.12.: more freedom, as in Discord). Nobody writes with them, except
// numbers on the number pad: such a key is then missing there, and the page says so. Left and right belong to the game. A Mac lets no app see the
// mouse's other buttons just like that, and has no Pause and no Scroll Lock.
var soloKeys = []string{"Insert", "Delete", "Home", "End", "PageUp", "PageDown", "Pause", "ScrollLock", "Mouse3", "Mouse4", "Mouse5",
	"Num0", "Num1", "Num2", "Num3", "Num4", "Num5", "Num6", "Num7", "Num8", "Num9", "NumAdd", "NumSubtract", "NumMultiply", "NumDivide", "NumDecimal"}

func (k hotkey) solo() bool  { return slices.Contains(soloKeys, k.Key) }
func (k hotkey) mouse() bool { return strings.HasPrefix(k.Key, "Mouse") }

// plain: a letter or digit alone, as people write with it. Windows only looks at such a key (keywatch.go).
func (k hotkey) plain() bool { return len(k.Key) == 1 && !k.Ctrl && !k.Alt && !k.Shift && !k.Cmd }

func (k hotkey) String() string {
	var parts []string
	for _, m := range []struct {
		on   bool
		name string
	}{{k.Ctrl, "Ctrl"}, {k.Alt, "Alt"}, {k.Shift, "Shift"}, {k.Cmd, "Cmd"}} {
		if m.on {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, k.Key), "+")
}

var (
	errHotkey    = errors.New("hotkey.invalid")
	errHotkeyCmd = errors.New("hotkey.cmd")
)

// parseHotkey reads a key as the app writes it. On a Mac a letter or digit needs a modifier: the system takes it from
// every program there, so it would be missing in the game's chat. An F-key may stand alone.
func parseHotkey(s string) (hotkey, error) {
	var k hotkey
	parts := strings.Split(strings.TrimSpace(s), "+")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if i < len(parts)-1 {
			switch strings.ToLower(p) {
			case "ctrl", "control":
				k.Ctrl = true
			case "alt", "option":
				k.Alt = true
			case "shift":
				k.Shift = true
			case "cmd", "command":
				k.Cmd = true
			default:
				return k, errHotkey
			}
			continue
		}
		solo := slices.IndexFunc(soloKeys, func(s string) bool { return strings.EqualFold(s, p) })
		p = strings.ToUpper(p)
		switch {
		case solo >= 0:
			p = soloKeys[solo]
			if runtime.GOOS == "darwin" && (strings.HasPrefix(p, "Mouse") || p == "Pause" || p == "ScrollLock") {
				return k, errHotkey
			}
		case len(p) == 1 && (p[0] >= 'A' && p[0] <= 'Z' || p[0] >= '0' && p[0] <= '9'):
		case len(p) >= 2 && p[0] == 'F':
			n, err := strconv.Atoi(p[1:])
			if err != nil || n < 1 || n > 24 {
				return k, errHotkey
			}
		default:
			return k, errHotkey
		}
		k.Key = p
	}
	if k.Key == "" || k.plain() && runtime.GOOS == "darwin" {
		return k, errHotkey
	}
	if k.Cmd && runtime.GOOS != "darwin" {
		return k, errHotkey
	}
	if k.Cmd && !(k.Alt || k.Ctrl || k.Shift) { // ⌘ and a key alone belong to the Mac's menus (⌘C, ⌘Q …)
		return k, errHotkeyCmd
	}
	return k, nil
}

// defaultHotkeys are the keys without a choice of the player: Shift+F8/F9/F10, F7 and F6; on a Mac ⌘⌥O/M/P, because the
// F-keys of a MacBook need fn there (the Mac version also takes Shift+F8 … while the keys are the default), and ⌃⌥B
// for the build: many letters with ⌘⌥ are taken in drawing programs, and four keys at once are too many (nixny, 29.12.).
// "item" and "craft" have none: copying an item is enough (nixny, 30.12.: "strg c als only shortcut"), and who wants a key
// for its card sets one.
func defaultHotkeys() map[string]string {
	if runtime.GOOS == "darwin" {
		return map[string]string{"show": "Alt+Cmd+O", "sound": "Alt+Cmd+M", "menu": "Alt+Cmd+P", "item": "", "glance": "Ctrl+Alt+B", "craft": ""}
	}
	if sideName != "" { // the installed app beside it has the others; it knows no key of the tools
		return map[string]string{"show": "Ctrl+Shift+F8", "sound": "Ctrl+Shift+F9", "menu": "Ctrl+Shift+F10", "item": "", "glance": "Shift+F6", "craft": ""}
	}
	return map[string]string{"show": "Shift+F8", "sound": "Shift+F9", "menu": "Shift+F10", "item": "", "glance": "Shift+F6", "craft": ""}
}

// hotkeysNow are the keys in use: the player's choice, else the default. A default the player gave to something else
// already (a function that came with a newer version) is none: "". Call with a.mu held.
func (a *app) hotkeysNow() map[string]string {
	out, taken := defaultHotkeys(), map[string]string{}
	for name, v := range a.set.Hotkeys {
		if k, err := parseHotkey(v); err == nil {
			out[name] = k.String()
			taken[k.String()] = name
		}
	}
	for name, v := range out {
		if by := taken[v]; by != "" && by != name && a.set.Hotkeys[name] == "" {
			out[name] = ""
		}
	}
	return out
}

// recMax: a page that chooses a key and is gone without a word gets no longer than this.
const recMax = 30 * time.Second

// handleKeysFree gives the keys back to the computer while the player chooses one in the app: the system keeps a key the
// app holds to itself, so the page would never see it and could not say that it is taken.
func (a *app) handleKeysFree(w http.ResponseWriter, r *http.Request) any {
	var in struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in); err != nil {
		return map[string]string{"error": "input.invalid"}
	}
	a.mu.Lock()
	a.keysDone()
	if a.keysFree = in.On; in.On {
		var t *time.Timer
		t = time.AfterFunc(recMax, func() {
			a.mu.Lock()
			late := a.keysBack != t // chosen meanwhile, or another one is being chosen
			if !late {
				a.keysFree, a.keysBack = false, nil
			}
			a.mu.Unlock()
			if !late {
				hotkeysChanged(a)
			}
		})
		a.keysBack = t
	}
	a.mu.Unlock()
	hotkeysChanged(a)
	return map[string]bool{"ok": true}
}

// keysDone ends the choosing of a key; hotkeysChanged then takes the keys again. a.mu is held.
func (a *app) keysDone() {
	if a.keysBack != nil {
		a.keysBack.Stop()
	}
	a.keysFree, a.keysBack = false, nil
}

// keyTaken says on a card and in app.log that another program has a key; once for each, as the keys are taken anew after
// every choice and whenever the game comes to the front.
func (a *app) keyTaken(k string, why any) {
	a.mu.Lock()
	told := slices.Contains(a.keysTold, k)
	if !told {
		a.keysTold = append(a.keysTold, k)
	}
	a.mu.Unlock()
	if !told {
		log.Printf("hotkey %s: %v", k, why)
		a.cards.push(overlayEvent{Kind: "error", Key: "hotkey", Arg: k})
	}
}

// hotkeysHeld are the keys the app takes from the system now: hotkeysNow, the card's own two only while the game is in front
// (craftkey.go), or none while one is chosen. a.mu is held.
func (a *app) hotkeysHeld() map[string]string {
	if a.keysFree {
		return nil
	}
	keys := a.hotkeysNow()
	if !a.tools.craft.front.Load() {
		keys["item"], keys["craft"] = "", ""
	}
	return keys
}

// craftToo is the crafting key with Ctrl (on a Mac ⌘ as well): it follows right after the copying, whose key may still be
// down. Only where nothing else is on that key. A mouse button has none, nor has a letter alone, or C would take Ctrl+C from
// the game; and on Windows Ctrl+Alt is AltGr, which writes the @.
func craftToo(keys map[string]string) (out []hotkey) {
	k, err := parseHotkey(keys["craft"])
	if err != nil || k.mouse() || k.plain() || k.Ctrl || k.Cmd || k.Alt && runtime.GOOS != "darwin" {
		return nil
	}
	ctrl, cmd := k, k
	ctrl.Ctrl, cmd.Cmd = true, true
	for _, x := range []hotkey{ctrl, cmd} {
		if x.Cmd && runtime.GOOS != "darwin" {
			continue
		}
		if _, err := parseHotkey(x.String()); err == nil && !slices.Contains(slices.Collect(maps.Values(keys)), x.String()) {
			out = append(out, x)
		}
	}
	return out
}

// hotkeysChanged registers the keys again after the player chose new ones; set by the system's part
// (tray_windows.go, the Mac version). Without one the keys apply at the next start.
var hotkeysChanged = func(a *app) {}

// setHotkeys checks and takes the player's choice (from the settings page): "" puts a key back to the default.
// Two functions on one key are refused. Call with a.mu held.
func (a *app) setHotkeys(in map[string]string) error {
	next := map[string]string{}
	for name, v := range a.set.Hotkeys {
		next[name] = v
	}
	for name, v := range in {
		known := false
		for _, n := range hotkeyNames {
			known = known || n == name
		}
		if !known {
			return errHotkey
		}
		if v == "" {
			delete(next, name)
			continue
		}
		k, err := parseHotkey(v)
		if err != nil {
			return err
		}
		next[name] = k.String()
	}
	now := defaultHotkeys()
	for name, v := range next {
		now[name] = v
	}
	for name := range in { // only what is changed now: a default taken long ago stops no other key
		for other, v := range now {
			if other != name && v != "" && v == now[name] {
				return errors.New("hotkey.same")
			}
		}
	}
	if len(next) == 0 {
		next = nil
	}
	a.set.Hotkeys = next
	return nil
}

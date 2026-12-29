package main

// The glance, a card of its own over the game (windows.go menuKey): the build looked at last, piece by piece, and the item checked
// last. So the player sees them over the game, without leaving it.

import (
	"net/http"
	"slices"
)

func (a *app) handleGlance(w http.ResponseWriter, r *http.Request) any {
	switch r.URL.Query().Get("what") {
	case "head":
		return a.glanceHead()
	case "item":
		st := &a.tools.item
		st.mu.Lock()
		defer st.mu.Unlock()
		return map[string]any{"item": st.last}
	case "build":
		return a.glanceBuild()
	}
	return map[string]string{"error": "input.invalid"}
}

// glanceHead is what stands beside the rows: the player's level and what the item checked last is worth.
func (a *app) glanceHead() any {
	st := &a.tools.item
	st.mu.Lock()
	defer st.mu.Unlock()
	return map[string]any{"level": a.charLevel(), "item": st.last}
}

// charLevel is the level of the character played last; 0: not known.
func (a *app) charLevel() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.set.LastChar; c != nil {
		return c.Level
	}
	return 0
}

// glanceBuild is the build looked at last, as the window shows it, with the player's level.
func (a *app) glanceBuild() any {
	a.mu.Lock()
	file := a.set.BuildOpen
	a.mu.Unlock()
	f := a.readBuildOf(file)
	if f == nil { // none looked at yet, or it is gone: the first of the list, like the window
		rows, _ := a.buildRows()
		if i := slices.IndexFunc(rows, func(r buildRow) bool { return !r.Broken }); i >= 0 {
			f = a.readBuildOf(rows[i].File)
		}
	}
	if f == nil {
		return map[string]any{"name": ""}
	}
	v := a.buildView(f)
	v["level"] = a.charLevel()
	return v
}

func (a *app) readBuildOf(file string) *buildFile {
	path, ok := a.buildPath(file)
	if !ok {
		return nil
	}
	b, err := readBuildFile(path)
	if err != nil {
		return nil
	}
	f, err := parseBuild(b)
	if err != nil {
		return nil
	}
	return f
}

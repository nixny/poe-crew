package main

import (
	"bufio"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"poecrew/app/craft"
)

// Crew counts what the player's own clicks bring (app/craft learn.go): nobody publishes how rare the best tiers are, and what others have
// measured is theirs (nixny, 1.1.). One line for each throw in a file beside the settings, without any name or time. It is not sent
// anywhere.

const rollsKept = 20000 // lines that are read

type rollState struct {
	once   sync.Once
	mu     sync.Mutex
	throws []craft.Throw
	lesson *craft.Lesson
}

func (a *app) rollsPath() string {
	return filepath.Join(filepath.Dir(a.settingsPath), "craft-rolls.tsv")
}

// craftLearn has the calculations use what was counted until now. It is called where a new question begins, not after each click: the
// average of an item in the middle of its way must not move by itself.
func (a *app) craftLearn() {
	s := &a.tools.rolls
	s.once.Do(func() {
		f, err := os.Open(a.rollsPath())
		if err != nil {
			return
		}
		defer f.Close()
		for r := bufio.NewScanner(f); r.Scan() && len(s.throws) < rollsKept; {
			if t, ok := craft.ReadThrow(r.Text()); ok {
				s.throws = append(s.throws, t)
			}
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lesson == nil || s.lesson.Of != len(s.throws) {
		s.lesson = craft.Learn(s.throws)
		craft.SetLesson(s.lesson)
	}
}

// craftCount takes down what the last of these clicks has thrown. picked: only hits are copied, or some clicks were not. Then a goal
// says nothing about how often it comes, and is left out on both sides.
func (a *app) craftCount(old, now *craft.Found, steps []*craft.Step, goals []craft.Goal, picked bool) {
	step := steps[len(steps)-1]
	if len(steps) > 1 {
		old = &craft.Found{Item: craft.Item{Base: now.Base, Level: now.Level}}
	}
	t, ok := now.Throw(old, step, func(m *craft.Mod) bool {
		if picked {
			for _, g := range goals {
				if g.Reached(m) {
					return true
				}
			}
		}
		return false
	})
	if !ok {
		return
	}
	s := &a.tools.rolls
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lesson == nil || len(s.throws) >= rollsKept {
		return
	}
	s.throws = append(s.throws, t)
	f, err := os.OpenFile(a.rollsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = f.WriteString(strings.TrimSpace(t.String()) + "\n")
		if e := f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		log.Printf("crafting, counted throws: %v", err)
	}
}

// craftCounted is what the window says about it for this kind of item.
func (a *app) craftCounted(b *craft.Base) map[string]any {
	s := &a.tools.rolls
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lesson == nil {
		return map[string]any{"n": 0}
	}
	c, weapon, best := s.lesson.For(b)
	return map[string]any{"n": c.Throws, "top": c.Top, "even": c.Even, "weapon": weapon, "rare": best}
}

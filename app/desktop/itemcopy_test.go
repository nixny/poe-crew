package main

import (
	"testing"
)

func TestCopyWatch(t *testing.T) {
	w := copyWatch{at: 5}
	for i, c := range []struct {
		n     int64
		front bool
		want  bool
	}{
		{5, true, false},  // from before
		{6, true, false},  // it may still be writing
		{7, true, false},  //
		{7, true, true},   // now it stands still
		{7, true, false},  // once
		{8, false, false}, // copied in another program …
		{8, true, false},  // … stays unread when the game comes to the front
	} {
		if got := w.look(c.n, func() bool { return c.front }); got != c.want {
			t.Errorf("look %d: %v", i, got)
		}
	}
}

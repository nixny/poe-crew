package main

import "testing"

func TestOverlayQueue(t *testing.T) {
	q := &overlayQueue{}
	for i := 0; i < 60; i++ {
		q.push(overlayEvent{Kind: "death"})
	}
	if got := q.after(0); len(got) != 50 || got[0].ID != 11 || got[49].ID != 60 {
		t.Fatalf("keeps the latest 50: %d, first %d", len(got), got[0].ID)
	}
	if got := q.after(58); len(got) != 2 {
		t.Fatalf("after 58: %d", len(got))
	}
	if got := q.after(60); len(got) != 0 {
		t.Fatalf("nothing new: %d", len(got))
	}
}

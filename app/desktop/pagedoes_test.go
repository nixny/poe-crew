package main

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

// What the app's page does, run without a browser (testdata/page.js, page_tests.js): the assistant, the profile, the
// notes. A state that stays where it is over shows only there. Without node (no part of what the app needs) it is left out.
func TestPageDoes(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node here")
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
	defer stop()
	out, err := exec.CommandContext(ctx, node, "testdata/page.js", "web/app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

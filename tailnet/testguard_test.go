package tailnet

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A test that forgets its stand-ins gets an error and never reaches the real Tailscale, neither the control server
// nor the API.
func TestNoTestAsksRealTailscale(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := Start(ctx, Options{Dir: t.TempDir(), Hostname: "poecrew-a", AuthKey: "tskey-auth-invented"}); !errors.Is(err, errTestControl) {
		t.Fatalf("Start without a control server: %v", err)
	}
	if b := (&Admin{Secret: "tskey-client-invented-x"}).base(); !strings.HasSuffix(b, ".invalid") {
		t.Fatalf("the API would be asked at %s", b)
	}
}

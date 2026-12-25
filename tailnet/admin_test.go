package tailnet

import (
	"context"
	"strings"
	"testing"
	"time"

	"poecrew/tailnet/apitest"
)

const testSecret = "tskey-client-kTEST-abcdef"

func TestAdminKeysAndDevices(t *testing.T) {
	api := apitest.New(testSecret, DefaultTag)
	defer api.Close()
	ctx := context.Background()
	a := &Admin{Secret: testSecret, BaseURL: api.URL}

	k, err := a.NewKey(ctx, true, 400*24*time.Hour, "PoE Crew: Einladung für Änne")
	if err != nil {
		t.Fatal(err)
	}
	got := api.Keys[k.ID]
	if !got.Reusable || got.Seconds != 90*86400 || got.Note != "PoE Crew Einladung fr nne" || !api.HasKey(k.Secret) {
		t.Fatalf("key made as %+v", got)
	}
	if err := a.DeleteKey(ctx, k.ID); err != nil || api.KeyCount() != 0 {
		t.Fatalf("delete: %v, %d left", err, api.KeyCount())
	}
	if err := a.DeleteKey(ctx, k.ID); err != nil {
		t.Fatalf("deleting a gone key must count as done: %v", err)
	}

	api.AddDevice(apitest.Device{NodeID: "n1", Name: "poecrew-bo-abc123.tail1.ts.net", Addresses: []string{"100.64.0.5", "fd7a::5"}, Tags: []string{DefaultTag}})
	api.AddDevice(apitest.Device{NodeID: "n2", Name: "poecrew-cy-def456.tail1.ts.net", Addresses: []string{"100.64.0.6"}, Tags: []string{DefaultTag}})
	api.AddDevice(apitest.Device{NodeID: "own-laptop", Name: "laptop-abc123.tail1.ts.net", Addresses: []string{"100.64.0.7"}}) // no crew tag
	// A player may claim someone else's address in their profile; the name check keeps that device safe.
	n, err := a.RemoveDevicesAt(ctx, []string{"http://100.64.0.6:47821"}, "-abc123")
	if err != nil || n != 0 {
		t.Fatalf("removed %d of someone else's devices: %v", n, err)
	}
	n, err = a.RemoveDevicesAt(ctx, []string{"http://100.64.0.5:47821", "100.64.0.7", "nonsense"}, "-abc123")
	if err != nil || n != 1 {
		t.Fatalf("removed %d: %v", n, err)
	}
	if r := api.Removed(); len(r) != 1 || r[0] != "n1" {
		t.Fatalf("removed %v; untagged devices must stay", r)
	}
}

func TestAdminRefused(t *testing.T) {
	api := apitest.New(testSecret, DefaultTag)
	defer api.Close()
	ctx := context.Background()

	wrong := &Admin{Secret: "tskey-client-kTEST-wrong", BaseURL: api.URL}
	if _, err := wrong.NewKey(ctx, false, time.Hour, "x"); !IsAdminRefused(err) {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := (&Admin{Secret: "tskey-auth-xyz", BaseURL: api.URL}).NewKey(ctx, false, time.Hour, "x"); !IsAdminRefused(err) {
		t.Fatalf("an auth key is no OAuth secret: %v", err)
	}
	otherTag := &Admin{Secret: testSecret, BaseURL: api.URL, Tag: "tag:other"}
	_, err := otherTag.NewKey(ctx, false, time.Hour, "x")
	if !IsAdminRefused(err) || !strings.Contains(err.Error(), "tags") {
		t.Fatalf("tag the client may not use: %v", err)
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatal("error shows the secret")
	}
}

// Logged-out crew devices go; connected ones, tagged devices with expiry off and untagged devices stay.
func TestRemoveLoggedOut(t *testing.T) {
	api := apitest.New("tskey-client-k1-s", DefaultTag)
	defer api.Close()
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	api.AddDevice(apitest.Device{NodeID: "left", Name: "poecrew-ben-abc", Tags: []string{DefaultTag}, Expires: past})
	api.AddDevice(apitest.Device{NodeID: "on", Name: "poecrew-anna-def", Tags: []string{DefaultTag}, Expires: "0001-01-01T00:00:00Z"})
	api.AddDevice(apitest.Device{NodeID: "laptop", Name: "laptop", Expires: past})
	api.AddDevice(apitest.Device{NodeID: "friend", Name: "pc", Tags: []string{"tag:freunde"}, Expires: past})
	api.AddDevice(apitest.Device{NodeID: "server", Name: "poecrew-server.tail.ts.net", Tags: []string{DefaultTag}, Expires: past})
	api.AddDevice(apitest.Device{NodeID: "other", Name: "poecrew-eve-zzz", Tags: []string{DefaultTag}, Expires: past}) // another crew
	n, err := (&Admin{Secret: "tskey-client-k1-s", BaseURL: api.URL}).RemoveLoggedOut(context.Background(), []string{"-abc", "-def"})
	if err != nil || n != 1 {
		t.Fatalf("removed %d: %v", n, err)
	}
	if r := api.Removed(); len(r) != 1 || r[0] != "left" {
		t.Fatalf("removed %v", r)
	}
}

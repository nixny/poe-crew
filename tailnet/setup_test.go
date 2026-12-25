package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/tailscale/hujson"

	"poecrew/tailnet/apitest"
)

// defaultPolicy is what a new tailnet starts with (shortened), comments included.
const defaultPolicy = `// Example/default ACLs for unrestricted connections.
{
	// Define the tags which can be applied to devices and by which users.
	// "tagOwners": {
	//  	"tag:example": ["autogroup:admin"],
	// },

	"grants": [
		// Allow all connections.
		{"src": ["*"], "dst": ["*"], "ip": ["*"]},
	],

	"ssh": [
		{
			"action": "check",
			"src":    ["autogroup:member"],
			"dst":    ["autogroup:self"],
			"users":  ["autogroup:nonroot", "root"],
		},
	],
}
`

type policy struct {
	TagOwners map[string][]string `json:"tagOwners"`
	Grants    []rule              `json:"grants"`
	ACLs      []rule              `json:"acls"`
	SSH       []rule              `json:"ssh"`
}

func readPolicy(t *testing.T, s string) policy {
	t.Helper()
	b, err := hujson.Standardize([]byte(s))
	if err != nil {
		t.Fatalf("policy no longer parses: %v\n%s", err, s)
	}
	var p policy
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

const apiToken = "tskey-api-k9XyZ-abcdef"

func newSetupAPI(pol string) *apitest.API {
	api := apitest.New("tskey-client-unused-x", "")
	api.APIToken, api.Policy = apiToken, pol
	return api
}

func TestSetupNewTailnet(t *testing.T) {
	api := newSetupAPI(defaultPolicy)
	defer api.Close()
	res, err := Setup(context.Background(), apiToken, api.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !IsOAuthSecret(res.Secret) || !res.PolicyChanged || !res.Restricted || res.OpenRules {
		t.Fatalf("result %+v", res)
	}
	text := api.PolicyText()
	t.Logf("policy after the setup:\n%s", text)
	p := readPolicy(t, text)
	if got := p.TagOwners[DefaultTag]; len(got) != 1 || got[0] != "autogroup:admin" {
		t.Fatalf("tagOwners %v", p.TagOwners)
	}
	if len(p.Grants) != 2 || !slices.Equal(p.Grants[0].Src, []string{"autogroup:member", "autogroup:shared"}) || p.Grants[0].Dst[0] != "*" {
		t.Fatalf("grants %+v", p.Grants)
	}
	if g := p.Grants[1]; g.Src[0] != DefaultTag || g.Dst[0] != DefaultTag || g.IP[0] != "tcp:47821" {
		t.Fatalf("crew grant %+v", g)
	}
	if len(p.SSH) != 1 || p.SSH[0].Src[0] != "autogroup:member" {
		t.Fatalf("ssh changed: %+v", p.SSH)
	}
	for _, c := range []string{"// Allow all connections.", "// Example/default ACLs"} {
		if !strings.Contains(text, c) {
			t.Errorf("comment %q lost:\n%s", c, text)
		}
	}
	// The client works on its own, and the access token can go.
	if _, err := (&Admin{Secret: res.Secret, BaseURL: api.URL}).NewKey(context.Background(), false, 3600e9, "t"); err != nil {
		t.Fatalf("client: %v", err)
	}
	if err := DeleteAPIToken(context.Background(), apiToken, api.URL, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Setup(context.Background(), apiToken, api.URL, nil); !errors.Is(err, ErrSetupToken) {
		t.Fatalf("deleted token still works: %v", err)
	}
}

func TestSetupKeepsOtherTagsRules(t *testing.T) {
	pol := `{
		"tagOwners": {"tag:server": ["autogroup:admin"]},
		"acls": [{"action": "accept", "src": ["*"], "dst": ["*:*"]}],
	}`
	api := newSetupAPI(pol)
	defer api.Close()
	res, err := Setup(context.Background(), apiToken, api.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Restricted || res.OpenRules {
		t.Fatalf("other tags: restricted %v, warned %v", res.Restricted, res.OpenRules)
	}
	p := readPolicy(t, api.PolicyText())
	if p.TagOwners["tag:server"] == nil || p.TagOwners[DefaultTag] == nil {
		t.Fatalf("tagOwners %v", p.TagOwners)
	}
	// The other tag keeps everything it had; only the crew devices are left out.
	if !slices.Equal(p.ACLs[0].Src, []string{"autogroup:member", "autogroup:shared", "tag:server"}) || len(p.Grants) != 1 {
		t.Fatalf("acls %+v grants %+v", p.ACLs, p.Grants)
	}
}

// Tailscale refuses the narrowed rule (some unusual policy): tag and crew rule still go in, the "*" rule stays and
// the creator is warned.
func TestSetupFallsBackToWarning(t *testing.T) {
	api := newSetupAPI(defaultPolicy)
	api.Refuse = "autogroup:shared"
	defer api.Close()
	res, err := Setup(context.Background(), apiToken, api.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := readPolicy(t, api.PolicyText())
	if res.Restricted || !res.OpenRules || p.Grants[0].Src[0] != "*" || p.TagOwners[DefaultTag] == nil || len(p.Grants) != 2 {
		t.Fatalf("result %+v, grants %+v", res, p.Grants)
	}
}

// Rules that cover crew devices without "*" (all tagged devices, address ranges) cannot be narrowed: warn.
func TestSetupWarnsAboutBroadSources(t *testing.T) {
	for _, src := range []string{"autogroup:tagged", "autogroup:danger-all", "100.64.0.0/10"} {
		api := newSetupAPI(`{"grants": [{"src": ["` + src + `"], "dst": ["*"], "ip": ["*"]}]}`)
		res, err := Setup(context.Background(), apiToken, api.URL, nil)
		api.Close()
		if err != nil || !res.OpenRules {
			t.Fatalf("%s: result %+v: %v", src, res, err)
		}
	}
}

func TestSetupACLsOnlyAndAgain(t *testing.T) {
	api := newSetupAPI(`{"acls": [{"action": "accept", "src": ["*"], "dst": ["*:*"]}]}`)
	defer api.Close()
	if _, err := Setup(context.Background(), apiToken, api.URL, nil); err != nil {
		t.Fatal(err)
	}
	p := readPolicy(t, api.PolicyText())
	if p.ACLs[0].Src[0] != "autogroup:member" || len(p.Grants) != 1 {
		t.Fatalf("acls %+v grants %+v", p.ACLs, p.Grants)
	}
	// A second run (new token) changes nothing in the policy.
	api.APIToken = "tskey-api-k10-zzz"
	before := api.PolicyText()
	res, err := Setup(context.Background(), api.APIToken, api.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.PolicyChanged || api.PolicyText() != before {
		t.Fatalf("policy changed again: %+v\n%s", res, api.PolicyText())
	}
}

// Someone edits the policy in the console while the app changes it: the app reads it again and keeps their edit.
func TestSetupPolicyChangedMeanwhile(t *testing.T) {
	api := newSetupAPI(defaultPolicy)
	defer api.Close()
	var once atomic.Bool
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/acl") && once.CompareAndSwap(false, true) {
			api.SetPolicy(strings.Replace(defaultPolicy, `"ssh"`, `"groups": {"group:mine": ["me@example.com"]}, "ssh"`, 1))
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	if _, err := Setup(context.Background(), apiToken, api.URL, hc); err != nil {
		t.Fatal(err)
	}
	text := api.PolicyText()
	if !strings.Contains(text, "group:mine") || !strings.Contains(text, DefaultTag) {
		t.Fatalf("lost an edit:\n%s", text)
	}
}

func TestSetupRefusals(t *testing.T) {
	api := newSetupAPI(defaultPolicy)
	defer api.Close()
	for _, tok := range []string{"", "tskey-auth-x-y", "tskey-api-wrong-zzz"} {
		if _, err := Setup(context.Background(), tok, api.URL, nil); !errors.Is(err, ErrSetupToken) {
			t.Errorf("%q: %v", tok, err)
		}
	}
	if api.PolicyText() != defaultPolicy {
		t.Fatal("policy changed by a refused token")
	}
	if _, err := Setup(context.Background(), apiToken, "http://127.0.0.1:1", nil); !errors.Is(err, ErrSetupOffline) {
		t.Fatalf("offline: %v", err)
	}
	bad := newSetupAPI(`{ "grants": [ `)
	defer bad.Close()
	if _, err := Setup(context.Background(), apiToken, bad.URL, nil); !errors.Is(err, ErrSetupPolicy) {
		t.Fatalf("broken policy: %v", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A tailnet like the one tested for real: own devices may do everything, friends' PCs (other tag) and shared
// people only the dashboard. Nothing is open, nothing restricted; only tag and crew rule are added.
func TestSetupCarefulPolicy(t *testing.T) {
	api := newSetupAPI(`{
	"hosts": {"server": "100.113.0.1"},
	"tagOwners": {"tag:freunde": []},
	"grants": [
		{"src": ["autogroup:member"], "dst": ["*"], "ip": ["*"]},
		{"src": ["tag:freunde"], "dst": ["server"], "ip": ["tcp:80", "tcp:443"]},
		{"src": ["autogroup:shared"], "dst": ["server"], "ip": ["tcp:80", "tcp:443"]},
	],
}`)
	api.Shared = []string{"friend@example.com"}
	defer api.Close()
	res, err := Setup(context.Background(), apiToken, api.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := readPolicy(t, api.PolicyText())
	if res.Restricted || res.OpenRules || len(p.Grants) != 4 || p.Grants[0].Src[0] != "autogroup:member" || p.TagOwners[DefaultTag] == nil {
		t.Fatalf("result %+v, grants %+v", res, p.Grants)
	}
}

// A crew rule someone widened for a server sharing the tag (ports 80,47821) counts as present: nothing is added.
func TestSetupKeepsWidenedCrewRule(t *testing.T) {
	for _, pol := range []string{
		`{"tagOwners": {"tag:poecrew": ["autogroup:admin"]}, "grants": [{"src": ["tag:poecrew"], "dst": ["tag:poecrew"], "ip": ["tcp:80", "tcp:47821"]}]}`,
		`{"tagOwners": {"tag:poecrew": ["autogroup:admin"]}, "acls": [{"action": "accept", "src": ["tag:poecrew"], "dst": ["tag:poecrew:80,47821"]}]}`,
	} {
		api := newSetupAPI(pol)
		res, err := Setup(context.Background(), apiToken, api.URL, nil)
		api.Close()
		if err != nil || res.PolicyChanged {
			t.Fatalf("%s: changed %v, %v", pol, res.PolicyChanged, err)
		}
	}
}

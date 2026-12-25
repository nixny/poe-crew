package tailnet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

// The crew creator's one-time setup (TECHNIK-PLAN.md §5d): instead of editing the policy and making an OAuth client
// by hand, they make a short-lived API access token (tskey-api-…) and paste it into the app once. With it the app
//
//  1. adds the tag and the crew rule to the tailnet policy (existing rules stay; see crewPolicy),
//  2. makes the OAuth client (scopes auth_keys and devices:core, tag tag:poecrew) the app keeps from then on,
//  3. deletes the access token once the app is connected (DeleteAPIToken), so nothing with full rights is left.
//
// The access token is never stored. Until it is deleted the setup can simply run again: the policy is only changed
// once.

// CrewPort is the one port crew devices may reach on each other (the exchange, P2P-PLAN.md).
const CrewPort = 47821

// IsAPIToken tells whether s is an API access token, which the app only uses for the setup.
func IsAPIToken(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "tskey-api-") }

// Setup errors, so the app can say which step failed; each wraps Tailscale's own message where there is one.
var (
	ErrSetupToken   = errors.New("tailnet setup: access token not accepted") // wrong, expired, or not an admin
	ErrSetupPolicy  = errors.New("tailnet setup: policy not changed")        // unreadable or refused policy
	ErrSetupClient  = errors.New("tailnet setup: OAuth client not made")
	ErrSetupOffline = errors.New("tailnet setup: Tailscale not reachable")
)

// SetupResult is what the setup did.
type SetupResult struct {
	Secret        string // the new OAuth client's secret (tskey-client-…)
	PolicyChanged bool   // the tag or the rule had to be added
	Restricted    bool   // "everything to everything" rules now start at the owner's own devices, not at crew devices
	OpenRules     bool   // a rule still lets any device (crew devices too) reach everything: the creator is warned
}

// Setup sets up a tailnet for a crew with an API access token. base and hc may be empty / nil (Tailscale itself).
func Setup(ctx context.Context, token, base string, hc *http.Client) (SetupResult, error) {
	token = strings.TrimSpace(token)
	if !IsAPIToken(token) {
		return SetupResult{}, ErrSetupToken
	}
	a := &Admin{Secret: token, BaseURL: base, HTTP: hc}
	var res SetupResult

	// 1. Policy. Changed by someone else in between (412): read it again. Refused with the narrowed "everything"
	// rules (some unusual policy): add only tag and crew rule, and warn instead.
	restrict, again412 := true, false
	for try := 0; ; try++ {
		raw, etag, err := a.raw(ctx, "GET", "/api/v2/tailnet/-/acl", nil, "")
		if err != nil {
			return res, setupErr(ErrSetupToken, err)
		}
		out, restricted, open, changed, err := crewPolicy(raw, a.tag(), restrict)
		if err != nil {
			return res, fmt.Errorf("%w: %v", ErrSetupPolicy, err)
		}
		res.OpenRules = open
		if !changed {
			break
		}
		_, _, err = a.raw(ctx, "POST", "/api/v2/tailnet/-/acl", out, etag)
		var ae *apiError
		if errors.As(err, &ae) && try < 3 {
			if ae.Status == http.StatusPreconditionFailed && !again412 {
				again412 = true
				continue
			}
			if ae.Status == http.StatusBadRequest && restricted {
				restrict = false
				continue
			}
		}
		if err != nil {
			return res, setupErr(ErrSetupPolicy, err)
		}
		res.PolicyChanged, res.Restricted = true, restricted
		break
	}

	// 2. The OAuth client the app keeps.
	var c struct {
		Key string `json:"key"`
	}
	req := map[string]any{"keyType": "client", "scopes": []string{"auth_keys", "devices:core"}, "tags": []string{a.tag()},
		"description": "Crew app"}
	if err := a.call(ctx, "POST", "/api/v2/tailnet/-/keys", req, &c); err != nil {
		return res, setupErr(ErrSetupClient, err)
	}
	if !IsOAuthSecret(c.Key) {
		return res, fmt.Errorf("%w: the API returned no client secret", ErrSetupClient)
	}
	res.Secret = c.Key

	// It must work before the token goes: a token for it, and the device list (scope devices:core).
	if _, err := (&Admin{Secret: c.Key, BaseURL: base, HTTP: hc}).Devices(ctx); err != nil {
		return res, setupErr(ErrSetupClient, err)
	}
	return res, nil
}

// DeleteAPIToken lets an access token delete itself (it would also run out on its own).
func DeleteAPIToken(ctx context.Context, token, base string, hc *http.Client) error {
	id := keyID(token, "tskey-api-")
	if !IsAPIToken(token) || id == "" {
		return ErrSetupToken
	}
	return (&Admin{Secret: strings.TrimSpace(token), BaseURL: base, HTTP: hc}).DeleteKey(ctx, id)
}

// setupErr wraps a failed API call as the step's error, keeping Tailscale's message.
func setupErr(step, err error) error {
	var ae *apiError
	if errors.As(err, &ae) {
		if ae.Status == http.StatusUnauthorized {
			return fmt.Errorf("%w: %s", ErrSetupToken, ae.Message)
		}
		if ae.Status >= 500 || ae.Status == http.StatusTooManyRequests { // Tailscale's trouble, not this step's
			return fmt.Errorf("%w: %s", ErrSetupOffline, ae.Message)
		}
		return fmt.Errorf("%w: %s", step, ae.Message)
	}
	return fmt.Errorf("%w: %v", ErrSetupOffline, err)
}

// keyID is the id inside a key: the part after the prefix up to the next dash.
func keyID(key, prefix string) string {
	id, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(key), prefix), "-")
	if !ok {
		return ""
	}
	return id
}

// raw sends a request whose body is the policy file as text (HuJSON) and returns the answer as text and its ETag.
func (a *Admin) raw(ctx context.Context, method, path string, body []byte, etag string) ([]byte, string, error) {
	tok, err := a.accessToken(ctx)
	if err != nil {
		return nil, "", err
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base()+path, rd)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/hujson")
	if body != nil {
		req.Header.Set("Content-Type", "application/hujson")
	}
	if etag != "" {
		req.Header.Set("If-Match", fmt.Sprintf("%q", strings.Trim(etag, `"`)))
	}
	res, err := a.client().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, "", err
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(b, &e)
		return nil, "", &apiError{Status: res.StatusCode, Message: shorten(e.Message)}
	}
	return b, res.Header.Get("Etag"), nil
}

func shorten(s string) string {
	if len(s) > 200 {
		return s[:200]
	}
	return s
}

// crewPolicy adds what a crew needs to a tailnet policy and keeps everything else, comments included:
//
//   - the tag in tagOwners (owned by the tailnet's admins),
//   - a grant: crew devices reach crew devices on the crew port, nothing else.
//
// Tailscale rules only ever allow, so a rule "everything (*) to everything" would also let a friend's crew device
// reach the owner's own laptop. So a "*" source becomes everyone but the crew devices: autogroup:member (own and
// members' devices), autogroup:shared (people the tailnet is shared with) and every other tag, which changes
// nothing for any of them. With restrict false (Tailscale refused that) the rules stay and open reports them.
func crewPolicy(raw []byte, tag string, restrict bool) (out []byte, restricted, open, changed bool, err error) {
	// Two separate copies: standardizing blanks comments in place, and Clone shares the bytes.
	v, err := hujson.Parse(bytes.Clone(raw))
	if err != nil {
		return nil, false, false, false, err
	}
	std, err := hujson.Standardize(bytes.Clone(raw))
	if err != nil {
		return nil, false, false, false, err
	}
	var doc struct {
		TagOwners map[string]json.RawMessage `json:"tagOwners"`
		Grants    []rule                     `json:"grants"`
		ACLs      []rule                     `json:"acls"`
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(std, &doc); err != nil {
		return nil, false, false, false, err
	}
	json.Unmarshal(std, &top)

	var ops []map[string]any
	switch {
	case top["tagOwners"] == nil:
		ops = append(ops, map[string]any{"op": "add", "path": "/tagOwners", "value": map[string]any{tag: []string{"autogroup:admin"}}})
	case doc.TagOwners[tag] == nil:
		ops = append(ops, map[string]any{"op": "add", "path": "/tagOwners/" + pointerEscape(tag), "value": []string{"autogroup:admin"}})
	}
	port := fmt.Sprint(CrewPort)
	// Also found when someone widened it, e.g. ports "80,47821" for a server sharing the tag: never added twice.
	has := slices.ContainsFunc(doc.Grants, func(r rule) bool {
		return slices.Contains(r.Src, tag) && slices.Contains(r.Dst, tag) && slices.ContainsFunc(r.IP, func(s string) bool {
			return portsInclude(strings.TrimPrefix(s, "tcp:"), port)
		})
	}) || slices.ContainsFunc(doc.ACLs, func(r rule) bool {
		return slices.Contains(r.Src, tag) && slices.ContainsFunc(r.Dst, func(d string) bool {
			return strings.HasPrefix(d, tag+":") && portsInclude(strings.TrimPrefix(d, tag+":"), port)
		})
	})
	if !has {
		g := rule{Src: []string{tag}, Dst: []string{tag}, IP: []string{"tcp:" + port}}
		if top["grants"] == nil {
			ops = append(ops, map[string]any{"op": "add", "path": "/grants", "value": []any{g}})
		} else {
			ops = append(ops, map[string]any{"op": "add", "path": "/grants/-", "value": g})
		}
	}
	// Everyone but the crew devices: own and members' devices, shared people, every other tag.
	everyoneElse := []string{"autogroup:member", "autogroup:shared"}
	for _, t := range slices.Sorted(maps.Keys(doc.TagOwners)) {
		if t != tag {
			everyoneElse = append(everyoneElse, t)
		}
	}
	for _, part := range []struct {
		name  string
		rules []rule
	}{{"grants", doc.Grants}, {"acls", doc.ACLs}} {
		for i, r := range part.rules {
			if slices.ContainsFunc(r.Src, broadSource) {
				open = true // tagged devices or whole address ranges: cannot be narrowed safely, so warn
			}
			if !slices.Contains(r.Src, "*") {
				continue
			}
			if !restrict {
				open = true
				continue
			}
			src := slices.DeleteFunc(slices.Clone(r.Src), func(s string) bool { return s == "*" })
			for _, s := range everyoneElse {
				if !slices.Contains(src, s) {
					src = append(src, s)
				}
			}
			ops = append(ops, map[string]any{"op": "replace", "path": fmt.Sprintf("/%s/%d/src", part.name, i), "value": src})
			restricted = true
		}
	}
	if len(ops) == 0 {
		return raw, false, open, false, nil
	}
	p, _ := json.Marshal(ops)
	if err := v.Patch(p); err != nil {
		return nil, false, false, false, err
	}
	v.Format()
	return v.Pack(), restricted, open, true, nil
}

// portsInclude tells whether a port list such as "80,47821" or "*" contains port.
func portsInclude(list, port string) bool {
	return list == "*" || slices.Contains(strings.Split(list, ","), port)
}

// broadSource tells whether a rule's source also covers crew devices without naming "*": all tagged devices, everybody
// (danger-all, also from outside the tailnet), or an address range.
func broadSource(s string) bool {
	return s == "autogroup:tagged" || s == "autogroup:danger-all" || strings.Contains(s, "/") || s == "0.0.0.0" || s == "::"
}

// rule is the part of a grant or ACL rule the setup looks at.
type rule struct {
	Src []string `json:"src"`
	Dst []string `json:"dst"`
	IP  []string `json:"ip"`
}

// pointerEscape escapes a JSON Pointer token (RFC 6901).
func pointerEscape(s string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(s)
}

// ConsoleURL are the Tailscale pages the app's setup guide opens (nothing else may be opened from the app page).
// The admin console lives at console.tailscale.com, as Tailscale's docs name it; who is not signed in is sent to the
// sign-in page and back to the page they wanted (seen 2026-12-23).
var ConsoleURL = map[string]string{
	"start": "https://login.tailscale.com/start",
	"keys":  "https://console.tailscale.com/admin/settings/keys",
	"acl":   "https://console.tailscale.com/admin/acls/file",
	"oauth": "https://console.tailscale.com/admin/settings/trust-credentials",
}

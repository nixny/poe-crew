package tailnet

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"tailscale.com/util/testenv"
)

// DefaultTag is the tag every app and server of a crew carries; the tailnet policy lets tag:poecrew devices reach
// each other on the crew ports only (TECHNIK-PLAN.md §5).
const DefaultTag = "tag:poecrew"

// Admin looks after the crew's tailnet through Tailscale's API, with an OAuth client its owner made once in the
// admin console (scopes auth_keys and devices:core, tag tag:poecrew). It makes a fresh key for every invitation
// (no 90-day key to renew by hand) and removes the device of a player who was removed from the crew.
//
// The secret is only sent to the API's token address; it never goes into an invitation.
type Admin struct {
	Secret  string       // tskey-client-…, or tskey-api-… during the setup
	BaseURL string       // "" = https://api.tailscale.com
	Tag     string       // "" = DefaultTag
	HTTP    *http.Client // nil = a client with a 20 s limit

	mu    sync.Mutex
	token string
	until time.Time
}

// IsOAuthSecret tells whether s is an OAuth client secret (and not an ordinary auth key).
func IsOAuthSecret(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "tskey-client-") }

// ErrAdminRefused means Tailscale did not accept the OAuth client or it lacks a scope or the tag.
var ErrAdminRefused = errors.New("tailnet: admin access refused")

// IsAdminRefused tells whether err means the OAuth client was not accepted.
func IsAdminRefused(err error) bool { return errors.Is(err, ErrAdminRefused) }

// Key is an auth key the API made.
type Key struct {
	ID      string
	Secret  string
	Expires time.Time
}

// NewKey makes a pre-approved key for tagged devices. reusable keys serve an invitation that several friends may
// use; life is how long it can be used to join (devices joined with it stay). note shows in the admin console.
func (a *Admin) NewKey(ctx context.Context, reusable bool, life time.Duration, note string) (Key, error) {
	life = min(max(life, time.Minute), 90*24*time.Hour) // Tailscale allows at most 90 days
	req := map[string]any{
		"capabilities": map[string]any{"devices": map[string]any{"create": map[string]any{
			"reusable": reusable, "ephemeral": false, "preauthorized": true, "tags": []string{a.tag()},
		}}},
		"expirySeconds": int64(life / time.Second),
		"description":   keyNote(note),
	}
	var out struct {
		ID      string    `json:"id"`
		Key     string    `json:"key"`
		Expires time.Time `json:"expires"`
	}
	if err := a.call(ctx, "POST", "/api/v2/tailnet/-/keys", req, &out); err != nil {
		return Key{}, err
	}
	if !strings.HasPrefix(out.Key, "tskey-") {
		return Key{}, errors.New("tailnet: the API returned no key")
	}
	return Key{ID: out.ID, Secret: out.Key, Expires: out.Expires}, nil
}

// DeleteKey withdraws a key; one that is gone already counts as done.
func (a *Admin) DeleteKey(ctx context.Context, id string) error {
	err := a.call(ctx, "DELETE", "/api/v2/tailnet/-/keys/"+url.PathEscape(id), nil, nil)
	if isNotFound(err) {
		return nil
	}
	return err
}

// Device is a device of the tailnet as the API lists it.
type Device struct {
	ID        string   `json:"id"`
	NodeID    string   `json:"nodeId"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	Tags      []string `json:"tags"`
	Expires   string   `json:"expires"` // empty or year 1 for tagged devices; in the past once the device logged out
}

// Devices lists the tailnet's devices.
func (a *Admin) Devices(ctx context.Context) ([]Device, error) {
	var out struct {
		Devices []Device `json:"devices"`
	}
	err := a.call(ctx, "GET", "/api/v2/tailnet/-/devices", nil, &out)
	return out.Devices, err
}

// RemoveDevicesAt removes the crew devices (those with the crew's tag) that have one of the addresses (plain IPs
// or http://ip:port) and, if nameEnd is set, whose device name ends in it. Devices without the tag, such as the
// owner's own laptop, are never touched. It returns how many it removed.
func (a *Admin) RemoveDevicesAt(ctx context.Context, addrs []string, nameEnd string) (int, error) {
	devs, err := a.devicesAt(ctx, addrs, nameEnd)
	n := 0
	for _, d := range devs {
		id := d.NodeID
		if id == "" {
			id = d.ID
		}
		if err := a.call(ctx, "DELETE", "/api/v2/device/"+url.PathEscape(id), nil, nil); err != nil && !isNotFound(err) {
			return n, err
		}
		n++
	}
	return n, err
}

// HasDevice tells whether the crew device with this address and name end is in the tailnet.
func (a *Admin) HasDevice(ctx context.Context, addr, nameEnd string) (bool, error) {
	devs, err := a.devicesAt(ctx, []string{addr}, nameEnd)
	return len(devs) > 0, err
}

// devicesAt lists the crew devices RemoveDevicesAt would remove.
func (a *Admin) devicesAt(ctx context.Context, addrs []string, nameEnd string) ([]Device, error) {
	ips := map[string]bool{}
	for _, s := range addrs {
		if ip := hostIP(s); ip != "" {
			ips[ip] = true
		}
	}
	if len(ips) == 0 {
		return nil, nil
	}
	devs, err := a.Devices(ctx)
	if err != nil {
		return nil, err
	}
	var out []Device
	for _, d := range devs {
		if !slices.Contains(d.Tags, a.tag()) || !slices.ContainsFunc(d.Addresses, func(s string) bool { return ips[s] }) {
			continue
		}
		if host, _, _ := strings.Cut(d.Name, "."); nameEnd != "" && !strings.HasSuffix(host, nameEnd) {
			continue
		}
		out = append(out, d)
	}
	return out, nil
}

// RemoveLoggedOut removes crew devices (with the crew's tag) that logged out, such as the app of a player who left
// the crew: Tailscale keeps them listed as expired. Only devices whose name ends in one of nameEnds go (the crew's
// own players), so a server or another crew sharing the tag is never touched; devices without the tag never are.
// It returns how many it removed.
func (a *Admin) RemoveLoggedOut(ctx context.Context, nameEnds []string) (int, error) {
	devs, err := a.Devices(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range devs {
		exp, err := time.Parse(time.RFC3339, d.Expires)
		host, _, _ := strings.Cut(d.Name, ".")
		ours := slices.ContainsFunc(nameEnds, func(e string) bool { return e != "" && strings.HasSuffix(host, e) })
		if err != nil || !ours || !slices.Contains(d.Tags, a.tag()) || exp.Year() < 2000 || exp.After(time.Now()) {
			continue
		}
		id := d.NodeID
		if id == "" {
			id = d.ID
		}
		if err := a.call(ctx, "DELETE", "/api/v2/device/"+url.PathEscape(id), nil, nil); err != nil && !isNotFound(err) {
			return n, err
		}
		n++
	}
	return n, nil
}

// hostIP takes the IP out of "100.64.0.1" or "http://100.64.0.1:47821"; "" if there is none.
func hostIP(s string) string {
	s = strings.TrimSpace(s)
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		s = u.Hostname()
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return ""
}

// keyNote is what the admin console shows next to a key: letters, digits, spaces and dashes, at most 50.
func keyNote(s string) string {
	b := []rune{}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == ' ' || r == '-' {
			b = append(b, r)
		}
		if len(b) == 50 {
			break
		}
	}
	return strings.TrimSpace(string(b))
}

func (a *Admin) tag() string {
	if a.Tag != "" {
		return a.Tag
	}
	return DefaultTag
}

func (a *Admin) base() string {
	if a.BaseURL != "" {
		return strings.TrimRight(a.BaseURL, "/")
	}
	if testenv.InTest() { // a test never asks the real API (as errTestControl); this name leads nowhere
		return "http://test-without-base-url.invalid"
	}
	return "https://api.tailscale.com"
}

func (a *Admin) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// apiError is a refused API call; Message is Tailscale's own explanation (it never contains the secret).
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("tailnet api: %d %s", e.Status, e.Message) }

// A missing tag is a 400 ("requested tags [tag:poecrew] are invalid or not permitted"), like nothing else the app asks.
func (e *apiError) Unwrap() error {
	switch e.Status {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden:
		return ErrAdminRefused
	}
	return nil
}

func isNotFound(err error) bool {
	var e *apiError
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// accessToken trades the client secret for a short-lived token, kept until shortly before it runs out.
func (a *Admin) accessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && time.Now().Before(a.until) {
		return a.token, nil
	}
	secret := strings.TrimSpace(a.Secret)
	if IsAPIToken(secret) { // an access token is used as it is (only for the one-time setup, setup.go)
		return secret, nil
	}
	if !IsOAuthSecret(secret) {
		return "", fmt.Errorf("%w: not an OAuth client secret", ErrAdminRefused)
	}
	// The client ID is the part after "tskey-client-" up to the next dash.
	id, _, _ := strings.Cut(strings.TrimPrefix(secret, "tskey-client-"), "-")
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {id}, "client_secret": {secret}}
	req, err := http.NewRequestWithContext(ctx, "POST", a.base()+"/api/v2/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := a.do(req, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", fmt.Errorf("%w: no token", ErrAdminRefused)
	}
	a.token = out.Token
	a.until = time.Now().Add(time.Duration(max(out.Expires, 120))*time.Second - time.Minute)
	return a.token, nil
}

func (a *Admin) call(ctx context.Context, method, path string, in, out any) error {
	tok, err := a.accessToken(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return a.do(req, out)
}

func (a *Admin) do(req *http.Request, out any) error {
	res, err := a.client().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(b, &e)
		if len(e.Message) > 200 {
			e.Message = e.Message[:200]
		}
		return &apiError{Status: res.StatusCode, Message: e.Message}
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

// Package apitest is a stand-in for Tailscale's API in tests: OAuth token, auth keys and devices, with the checks
// the real API makes that matter to the app (secret, bearer token, tag).
package apitest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"

	"github.com/tailscale/hujson"
)

// API is a running fake. Secret is the one OAuth client secret it accepts; Tag the one tag that client may use.
type API struct {
	*httptest.Server
	Secret string
	Tag    string

	// APIToken, if set, is an access token (tskey-api-<id>-…) accepted as bearer for everything; the policy file
	// and making OAuth clients work only with it. Policy is the tailnet policy (HuJSON), Rev its version (ETag).
	APIToken string
	Policy   string
	Rev      int
	Clients  map[string]bool // secrets of OAuth clients made through the API, accepted like Secret
	Shared   []string        // logins of people in the tailnet through sharing
	Refuse   string          // a policy containing this text is refused as invalid (400)

	mu      sync.Mutex
	Keys    map[string]Key // by id
	Devices []Device
	Deleted []string // device ids removed through the API
	// OnDelete is called when a device is removed, for a test whose control server then has to shut it out.
	OnDelete func(id string)
	n        int
}

// Key is a key the fake made.
type Key struct {
	Secret   string
	Reusable bool
	Tags     []string
	Seconds  int64
	Note     string
}

// Device is a listed device.
type Device struct {
	NodeID    string   `json:"nodeId"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	Tags      []string `json:"tags"`
	Expires   string   `json:"expires,omitempty"`
}

const token = "fake-access-token"

// New starts the fake.
func New(secret, tag string) *API {
	a := &API{Secret: secret, Tag: tag, Keys: map[string]Key{}, Clients: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/oauth/token", a.token)
	mux.HandleFunc("POST /api/v2/tailnet/-/keys", a.auth(a.newKey))
	mux.HandleFunc("DELETE /api/v2/tailnet/-/keys/{id}", a.auth(a.deleteKey))
	mux.HandleFunc("GET /api/v2/tailnet/-/devices", a.auth(a.devices))
	mux.HandleFunc("DELETE /api/v2/device/{id}", a.auth(a.deleteDevice))
	mux.HandleFunc("GET /api/v2/tailnet/-/acl", a.auth(a.getPolicy))
	mux.HandleFunc("GET /api/v2/tailnet/-/users", a.auth(a.users))
	mux.HandleFunc("POST /api/v2/tailnet/-/acl", a.auth(a.setPolicy))
	a.Server = httptest.NewServer(mux)
	return a
}

// KeyCount is how many keys exist right now.
func (a *API) KeyCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.Keys)
}

// AddDevice lists a device.
func (a *API) AddDevice(d Device) {
	a.mu.Lock()
	a.Devices = append(a.Devices, d)
	a.mu.Unlock()
}

// Removed returns the removed device ids.
func (a *API) Removed() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.Deleted)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"message": msg})
}

func (a *API) token(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	known := r.ParseForm() == nil && (r.PostForm.Get("client_secret") == a.Secret || a.Clients[r.PostForm.Get("client_secret")])
	a.mu.Unlock()
	if !known || r.PostForm.Get("grant_type") != "client_credentials" {
		fail(w, http.StatusUnauthorized, "invalid client")
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 3600})
}

func (a *API) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		got := r.Header.Get("Authorization")
		if got != "Bearer "+token && (a.APIToken == "" || got != "Bearer "+a.APIToken) {
			fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if strings.Contains(r.URL.Path, "/acl") && got != "Bearer "+a.APIToken {
			fail(w, http.StatusForbidden, "missing scope policy_file")
			return
		}
		h(w, r)
	}
}

func (a *API) newKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Type   string   `json:"keyType"`
		Scopes []string `json:"scopes"`
		Tags   []string `json:"tags"`
		Caps   struct {
			Devices struct {
				Create struct {
					Reusable, Ephemeral, Preauthorized bool
					Tags                               []string
				} `json:"create"`
			} `json:"devices"`
		} `json:"capabilities"`
		Seconds int64  `json:"expirySeconds"`
		Note    string `json:"description"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if in.Type == "client" {
		a.newClient(w, r, in.Scopes, in.Tags, in.Note)
		return
	}
	c := in.Caps.Devices.Create
	if len(c.Tags) == 0 || slices.ContainsFunc(c.Tags, func(t string) bool { return t != a.Tag }) {
		fail(w, http.StatusBadRequest, "requested tags are invalid or not permitted")
		return
	}
	if in.Seconds <= 0 || in.Seconds > 90*86400 || len(in.Note) > 50 {
		fail(w, http.StatusBadRequest, "bad key request")
		return
	}
	a.n++
	id := fmt.Sprintf("k%d", a.n)
	k := Key{Secret: "tskey-auth-" + id + "-secret", Reusable: c.Reusable, Tags: c.Tags, Seconds: in.Seconds, Note: in.Note}
	a.Keys[id] = k
	json.NewEncoder(w).Encode(map[string]any{"id": id, "key": k.Secret})
}

// newClient makes an OAuth client, like the real API only with an access token and only for tags the policy has.
func (a *API) newClient(w http.ResponseWriter, r *http.Request, scopes, tags []string, note string) {
	if a.APIToken == "" || r.Header.Get("Authorization") != "Bearer "+a.APIToken {
		fail(w, http.StatusForbidden, "only an access token may make OAuth clients")
		return
	}
	var pol struct {
		TagOwners map[string][]string `json:"tagOwners"`
	}
	b, _ := hujson.Standardize([]byte(a.Policy))
	json.Unmarshal(b, &pol)
	if len(tags) == 0 || slices.ContainsFunc(tags, func(t string) bool { return pol.TagOwners[t] == nil }) {
		fail(w, http.StatusBadRequest, "requested tags are invalid or not permitted")
		return
	}
	if !slices.Contains(scopes, "auth_keys") || !slices.Contains(scopes, "devices:core") {
		fail(w, http.StatusBadRequest, "unexpected scopes")
		return
	}
	a.n++
	id := fmt.Sprintf("c%d", a.n)
	secret := "tskey-client-" + id + "-secret"
	a.Clients[secret] = true
	a.Tag = tags[0]
	json.NewEncoder(w).Encode(map[string]any{"id": id, "keyType": "client", "key": secret, "description": note})
}

func (a *API) users(w http.ResponseWriter, r *http.Request) {
	out := []map[string]string{}
	if r.URL.Query().Get("type") == "shared" {
		for _, l := range a.Shared {
			out = append(out, map[string]string{"loginName": l, "type": "shared"})
		}
	}
	json.NewEncoder(w).Encode(map[string]any{"users": out})
}

func (a *API) getPolicy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Etag", fmt.Sprintf("%q", fmt.Sprint(a.Rev)))
	w.Header().Set("Content-Type", "application/hujson")
	io.WriteString(w, a.Policy)
}

func (a *API) setPolicy(w http.ResponseWriter, r *http.Request) {
	if m := r.Header.Get("If-Match"); m != "" && m != fmt.Sprintf("%q", fmt.Sprint(a.Rev)) {
		fail(w, http.StatusPreconditionFailed, "precondition failed, invalid old hash")
		return
	}
	b, _ := io.ReadAll(r.Body)
	if a.Refuse != "" && strings.Contains(string(b), a.Refuse) {
		fail(w, http.StatusBadRequest, "invalid policy")
		return
	}
	if _, err := hujson.Standardize(append([]byte(nil), b...)); err != nil { // Standardize blanks comments in place
		fail(w, http.StatusBadRequest, "parse error")
		return
	}
	a.Policy = string(b)
	a.Rev++
	w.Write(b)
}

// SetPolicy replaces the policy as someone else would in the console.
func (a *API) SetPolicy(p string) {
	a.mu.Lock()
	a.Policy = p
	a.Rev++
	a.mu.Unlock()
}

// PolicyText is the current policy.
func (a *API) PolicyText() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Policy
}

func (a *API) deleteKey(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if a.APIToken != "" && strings.HasPrefix(a.APIToken, "tskey-api-"+id+"-") {
		a.APIToken = "" // the access token deleted itself
		return
	}
	if _, ok := a.Keys[id]; !ok {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	delete(a.Keys, id)
}

func (a *API) devices(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]any{"devices": a.Devices})
}

func (a *API) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	i := slices.IndexFunc(a.Devices, func(d Device) bool { return d.NodeID == id })
	if i < 0 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	a.Devices = slices.Delete(a.Devices, i, i+1)
	a.Deleted = append(a.Deleted, id)
	if a.OnDelete != nil {
		a.OnDelete(id)
	}
}

// HasKey reports whether a key with this secret exists.
func (a *API) HasKey(secret string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, k := range a.Keys {
		if k.Secret == secret {
			return true
		}
	}
	return false
}

package webui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"github.com/undecuple/open-net/app/framework"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// decode is the one parser every action body goes through; its refusals were uncovered by `go test -cover`.
func TestDecodeIsStrict(t *testing.T) {
	type body struct {
		Label string `json:"label"`
		N     int    `json:"n"`
	}
	deep := strings.Repeat(`{"x":`, 17) + `1` + strings.Repeat(`}`, 17)
	ok16 := `{"label":"a"}`
	cases := []struct {
		name, in string
		want     string // "" = accepted
	}{
		{"plain object", `{"label":"a","n":2}`, ""},
		{"spaces around", " \n{\"label\":\"a\"}\n ", ""},
		{"empty object", `{}`, ""},
		{"not an object", `[1]`, "Expected an action object"},
		{"a string", `"x"`, "Expected an action object"},
		{"empty body", ``, "Expected an action object"},
		{"one brace", `{`, "Expected an action object"},
		{"truncated", `{"label":`, "Expected an action object"},
		{"truncated value", `{"label":"a`, "Expected an action object"},
		{"invalid utf-8", "{\"label\":\"\xff\"}", "Action exceeds its input limit"},
		{"over the limit", `{"label":"` + strings.Repeat("a", maxInput) + `"}`, "Action exceeds its input limit"},
		{"duplicate key", `{"label":"a","label":"b"}`, "Duplicate or invalid JSON field"},
		{"duplicate key, nested", `{"label":{"a":1,"a":2}}`, "Duplicate or invalid JSON field"},
		{"upper case key", `{"Label":"a"}`, "Duplicate or invalid JSON field"},
		{"nested too deep", deep, "Action nesting exceeds limit"},
		{"two objects", ok16 + ok16, "Expected one JSON action"},
		{"trailing garbage", ok16 + `x`, "Expected an action object"},
		{"object then array", ok16 + `[]`, "Expected an action object"},
		{"unknown field", `{"label":"a","other":1}`, "Unknown or invalid action field"},
		{"wrong type", `{"label":5}`, "Unknown or invalid action field"},
		{"null value", `{"label":null}`, ""},
		{"bad token", `{"label":a}`, "Invalid JSON action"},
	}
	for _, c := range cases {
		var q body
		err := decode(httptest.NewRequest("POST", "/api/x", strings.NewReader(c.in)), &q)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.want != "" && err == nil:
			t.Errorf("%s: accepted %q", c.name, c.in)
		case c.want != "" && err.Error() != c.want:
			t.Errorf("%s: error %q, want %q", c.name, err, c.want)
		}
	}
	// the deepest accepted nesting is 16 levels
	var q map[string]any
	if err := decode(httptest.NewRequest("POST", "/api/x", strings.NewReader(strings.Repeat(`{"x":`, 16)+`1`+strings.Repeat(`}`, 16))), &q); err != nil {
		t.Errorf("16 levels refused: %v", err)
	}
}

// The restore and friends actions take their input from the page: an archive that is too long, not strict base64 or
// not decryptable must be refused without changing the profile, and friends need an explicit HTTPS service.
func TestPersonalActionsRefuseBadInput(t *testing.T) {
	f := serveUI(t)
	saveRole(t, f, "both", map[string]any{"server": "127.0.0.1:36300", "host_address": "127.0.0.1:36400"})
	callUI(t, f, f.token, "/api/profile/create", map[string]string{"label": "Synthetic restore player"}, 200)
	before := callUI(t, f, f.token, "/api/state", nil, 200)
	var s0 State
	if json.Unmarshal(before, &s0) != nil || s0.Profile.AccountID == "" {
		t.Fatal("no profile to protect")
	}
	good := base64.StdEncoding.EncodeToString([]byte("not a backup but valid base64 text"))
	// not even base64: refused before anything is opened, as an invalid backup
	for name, archive := range map[string]string{
		"not base64":       "!!not base64!!",
		"missing padding":  "QQ=",
		"bad padding bits": "QR==", // only Strict() refuses the non-zero trailing bits
	} {
		q, _ := json.Marshal(map[string]string{"archive": archive, "passphrase": "synthetic phrase"})
		if st, msg := callUIText(t, f, "/api/profile/restore", string(q)); st == 200 || !strings.Contains(msg, "Invalid encrypted backup") {
			t.Errorf("restore, %s: status %d, %q", name, st, msg)
		}
	}
	// well-formed base64 that is no backup: refused later, never a success
	for name, archive := range map[string]string{"text": good, "empty": ""} {
		if got := callUIAny(t, f, "/api/profile/restore", map[string]string{"archive": archive, "passphrase": "synthetic phrase"}); got == 200 {
			t.Errorf("restore of %s that is no backup accepted", name)
		}
	}
	// one base64 character over the limit is named as such; at the limit the text is read (and then refused as no backup)
	limit := base64.StdEncoding.EncodedLen(framework.MaxStateBytes + 52)
	over, _ := json.Marshal(map[string]string{"archive": strings.Repeat("A", limit+4), "passphrase": "synthetic phrase"})
	if st, msg := callUIText(t, f, "/api/profile/restore", string(over)); st == 200 || !strings.Contains(msg, "Backup exceeds its limit") {
		t.Errorf("an archive over the limit: status %d, %q", st, msg)
	}
	atLimit, _ := json.Marshal(map[string]string{"archive": strings.Repeat("A", limit), "passphrase": "synthetic phrase"})
	if st, msg := callUIText(t, f, "/api/profile/restore", string(atLimit)); st == 200 || strings.Contains(msg, "exceeds its limit") {
		t.Errorf("an archive at the limit: status %d, %q", st, msg)
	}
	// a real backup under the wrong passphrase must not restore either
	backup := callUI(t, f, f.token, "/api/profile/export", map[string]string{"passphrase": "synthetic right phrase"}, 200)
	enc := base64.StdEncoding.EncodeToString(backup)
	if got := callUIAny(t, f, "/api/profile/restore", map[string]string{"archive": enc, "passphrase": "synthetic wrong phrase"}); got == 200 {
		t.Error("restore with the wrong passphrase accepted")
	}
	// friends: no service chosen in Settings
	if st, msg := callUIText(t, f, "/api/friends", `{"action":"list","id":""}`); st != 400 || !strings.Contains(msg, "Choose an HTTPS friend service") {
		t.Errorf("friends with no service set: status %d, %q", st, msg)
	}
	// fields outside the action are refused, and a second field of the same name too
	if got := callUIAny(t, f, "/api/profile/create", map[string]string{"label": "x", "extra": "y"}); got == 200 {
		t.Error("an unknown field was accepted")
	}
	if got := callUIRaw(t, f, "/api/grant", `{"title":"A","title":"B"}`); got == 200 {
		t.Error("a duplicate field was accepted")
	}
	after := callUI(t, f, f.token, "/api/state", nil, 200)
	var s1 State
	if json.Unmarshal(after, &s1) != nil || s1.Profile.AccountID != s0.Profile.AccountID {
		t.Error("a refused action changed the profile")
	}
}

// callUIAny posts a JSON body and returns the status without failing the test on it.
func callUIAny(t *testing.T, f fixture, path string, body any) int {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return callUIRaw(t, f, path, string(b))
}

func callUIRaw(t *testing.T, f fixture, path, body string) int {
	t.Helper()
	status, _ := callUIText(t, f, path, body)
	return status
}

// callUIText posts a raw body and returns the status and the reply text.
func callUIText(t *testing.T, f fixture, path, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", f.origin+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Authorization", "Bearer "+f.token)
	req.Header.Set("Origin", f.origin)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return res.StatusCode, string(b)
}

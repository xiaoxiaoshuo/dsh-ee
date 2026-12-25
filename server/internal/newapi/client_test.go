package newapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateBaseURL(t *testing.T) {
	for _, base := range []string{
		"https://gateway.example/v1", "https://gateway.example:444/new-api/v1/",
		"http://127.0.0.1:3000/v1", "http://[::1]/v1", "http://[fd00::23]/v1",
		"http://10.1.2.3/instance.one/v1", "http://172.20.0.3:3000/api/v1", "http://192.168.200.23/v1",
	} {
		if err := ValidateBaseURL(base); err != nil {
			t.Errorf("rejected %q: %v", base, err)
		}
	}
	for _, base := range []string{
		"", "//gateway.example/v1", "https:///v1", "file:///v1", "https://gateway.example",
		"http://localhost/v1", "http://gateway.example/v1", "http://127.0.0.1.example/v1",
		"http://203.0.113.2/v1", "http://169.254.1.2/v1", "http://0.0.0.0/v1",
		"https://user:password@host/v1", "https://@host/v1", "https://host/v1?x=abc",
		"https://host/v1?", "https://host/v1#fragment", "https://host/v1#", "https://host/v1/api",
		"https://host/../v1", "https://host/./v1", "https://host//v1", "https://host/v1//",
		"https://host/x%2fy/v1", "https://host/%2E%2E/v1", "https://host/other\\path/v1",
		"https://host/%76%31", "https://host:0/v1", "https://host:65536/v1", "https://host:/v1",
		"https://[::1%25eth0]/v1", "https://a..b/v1", "https://host/;foo/v1", "https://host/v1\n",
	} {
		if err := ValidateBaseURL(base); err == nil {
			t.Errorf("accepted ambiguous or untrusted address %q", base)
		}
	}
}

const (
	testPAT   = "nap_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	testKey   = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKL"
	selfBody  = `{"success":true,"data":{"id":37,"username":"123","role":1,"status":1}}`
	tokenBody = `{"success":true,"data":{"id":456,"user_id":37,"status":1,"expired_time":-1,"key":"1234**********5678"}}`
)

func testServer(t *testing.T, replies ...string) (string, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	want := []string{"GET /panel/api/user/self", "GET /panel/api/token/456", "POST /panel/api/token/456/key"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		if i >= len(replies) || i >= len(want) || r.Method+" "+r.URL.RequestURI() != want[i] {
			t.Errorf("unexpected request at step %d", i+1)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testPAT || r.Header.Get("New-Api-User") != "37" {
			t.Error("missing employee authentication")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, replies[i])
	}))
	t.Cleanup(server.Close)
	return server.URL + "/panel/v1/", &calls
}

func TestResolveKey(t *testing.T) {
	for _, prefix := range []string{"", "sk-"} {
		t.Run("prefix="+prefix, func(t *testing.T) {
			meta := tokenBody
			if prefix != "" {
				meta = strings.Replace(meta, "-1", strconv.FormatInt(time.Now().Unix()+3600, 10), 1)
			}
			base, calls := testServer(t, selfBody, meta, fmt.Sprintf(`{"success":true,"data":{"key":%q}}`, prefix+testKey))
			key, err := ResolveKey(t.Context(), base, 123, 37, 456, testPAT)
			if err != nil || key != "sk-"+testKey || calls.Load() != 3 {
				t.Fatalf("wanted normalized key after 3 calls, got %d calls, err=%v", calls.Load(), err)
			}
		})
	}
}

func TestResolveKeyRejectsBeforeReveal(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		step           int
	}{
		{"wrong user", "37", "38", 1},
		{"noncanonical username", "123", "0123", 1},
		{"other employee", "123", "456", 1},
		{"disabled user", `"status":1`, `"status":2`, 1},
		{"admin", `"role":1`, `"role":10`, 1},
		{"wrong owner", "37", "38", 2},
		{"wrong token", "456", "457", 2},
		{"disabled token", `"status":1`, `"status":2`, 2},
		{"expired token", "-1", "1", 2},
		{"missing expiration", `"expired_time":-1,`, "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := []string{selfBody, tokenBody}
			replies[tc.step-1] = strings.Replace(replies[tc.step-1], tc.from, tc.to, 1)
			base, calls := testServer(t, replies[:tc.step]...)
			key, err := ResolveKey(t.Context(), base, 123, 37, 456, testPAT)
			if err == nil || key != "" || int(calls.Load()) != tc.step {
				t.Fatalf("did not stop at step %d, got %d calls, err=%v", tc.step, calls.Load(), err)
			}
		})
	}
}

func TestResolveKeyInvalidInputs(t *testing.T) {
	base, calls := testServer(t)
	for _, pat := range []string{"", "nap_", "sk-" + testKey, "nap_fake\r\nInjected: value"} {
		if key, err := ResolveKey(t.Context(), base, 123, 37, 456, pat); err == nil || key != "" {
			t.Fatal("invalid PAT accepted")
		}
	}
	for _, ids := range [][3]int64{{0, 37, 456}, {123, -1, 456}, {123, 37, 0}} {
		if key, err := ResolveKey(t.Context(), base, ids[0], ids[1], ids[2], testPAT); err == nil || key != "" {
			t.Fatal("invalid IDs accepted")
		}
	}
	if _, err := ResolveKey(t.Context(), base+"?foo", 123, 37, 456, testPAT); err == nil || calls.Load() != 0 {
		t.Fatal("unexpected upstream request")
	}
}

func TestResolveKeyUntrustedResponses(t *testing.T) {
	for i, body := range []string{
		`{"success":false,"message":"` + testPAT + " " + testKey + `","data":{"key":"abc"}}`,
		`{"success":true,"data":{"key":"****"}}`,
		`{"success":true,"data":{"key":"sk-"}}`,
		`{"success":true,"data":{"key":"sk-sk-abc"}}`,
		`{"success":true,"data":{"key":"` + testPAT + `"}}`,
		`{"success":true,"data":null}`,
		`{"success":true,"data":{"key":"abc"}}` + strings.Repeat(" ", maxResponse),
		"not json " + testKey,
	} {
		base, _ := testServer(t, selfBody, tokenBody, body)
		got, err := ResolveKey(t.Context(), base, 123, 37, 456, testPAT)
		if err == nil || got != "" || strings.Contains(err.Error(), testPAT) || strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), base) {
			t.Fatalf("unsafe handling of response %d", i)
		}
	}
}

func TestResolveKeyNoRedirectOrProxy(t *testing.T) {
	var unexpected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { unexpected.Store(true) }))
	defer target.Close()
	t.Setenv("HTTP_PROXY", target.URL)
	var reached atomic.Bool
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached.Store(true)
		http.Redirect(w, r, target.URL+"/?unexpected="+testKey, http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	got, err := ResolveKey(t.Context(), first.URL+"/v1", 123, 37, 456, testPAT)
	if err == nil || got != "" || !reached.Load() || unexpected.Load() || strings.Contains(err.Error(), testKey) {
		t.Fatal("redirect, proxy or error disclosure")
	}
}

func TestResolveKeyDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if got, err := ResolveKey(ctx, srv.URL+"/v1", 123, 37, 456, testPAT); err == nil || got != "" {
		t.Fatal("ignored cancellation")
	}
}

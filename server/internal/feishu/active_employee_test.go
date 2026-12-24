package feishu

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func activeEmployeeClient(t *testing.T, user any, dept http.HandlerFunc) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /open-apis/auth/v3/tenant_access_token/internal", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]string
		if json.NewDecoder(r.Body).Decode(&req) != nil || req["app_id"] != "app" || req["app_secret"] != "test-secret" {
			t.Error("wrong application credentials")
		}
		_, _ = w.Write([]byte(`{"code":0,"tenant_access_token":"test-token"}`))
	})
	mux.HandleFunc("GET /open-apis/contact/v3/users/ou_test", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("user_id_type") != "open_id" {
			t.Error("expected open_id")
		}
		if handle, ok := user.(http.HandlerFunc); ok {
			handle(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"user": user}})
	})
	if dept != nil {
		mux.HandleFunc("GET /open-apis/contact/v3/departments/{id}", dept)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && (r.Header.Get("Authorization") != "Bearer test-token" ||
			r.URL.Query().Get("department_id_type") != "open_department_id") {
			t.Error("missing token or wrong department ID type")
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return NewClient(s.URL, "app", "test-secret", s.Client())
}

func activeEmployeeRecord(depts ...string) map[string]any {
	return map[string]any{
		"open_id": "ou_test", "name": " 用户甲 ", "department_ids": depts,
		"status": map[string]bool{"is_activated": true, "is_frozen": false, "is_resigned": false, "is_exited": false, "is_unjoin": false},
	}
}

func TestLookupActiveEmployee(t *testing.T) {
	var calls []string
	client := activeEmployeeClient(t, activeEmployeeRecord("0", "od-aa", "od-aa", "od-bb"), func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		calls = append(calls, id)
		dept := map[string]any{"open_department_id": id, "parent_department_id": "0", "name": " 部门" + id,
			"status": map[string]bool{"is_deleted": false}}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"department": dept}})
	})
	got, err := client.LookupActiveEmployee(t.Context(), "ou_test")
	want := &ActiveEmployee{OpenID: "ou_test", Name: "用户甲", Departments: []Department{
		{ID: "od-aa", ParentID: "0", Name: "部门od-aa"}, {ID: "od-bb", ParentID: "0", Name: "部门od-bb"},
	}}
	if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(calls, []string{"od-aa", "od-bb"}) {
		t.Fatalf("lookup = %+v, %v, department requests = %v", got, err, calls)
	}
	root := activeEmployeeClient(t, activeEmployeeRecord("0"), nil)
	got, err = root.LookupActiveEmployee(t.Context(), "ou_test")
	if err != nil || got == nil || len(got.Departments) != 0 {
		t.Fatalf("root-only employee = %+v, %v", got, err)
	}
}

func TestLookupActiveEmployeeRejectsUnconfirmedIdentity(t *testing.T) {
	for _, key := range []string{"is_activated", "is_frozen", "is_resigned", "is_exited", "is_unjoin"} {
		for _, mode := range []string{"missing", "inactive"} {
			t.Run(key+"/"+mode, func(t *testing.T) {
				user := activeEmployeeRecord("0")
				status := user["status"].(map[string]bool)
				if mode == "missing" {
					delete(status, key)
				} else {
					status[key] = !status[key]
				}
				expectEmployeeError(t, activeEmployeeClient(t, user, nil), ErrEmployeeDenied)
			})
		}
	}
	for key, value := range map[string]any{"open_id": "ou_other", "name": " ", "status": nil, "department_ids": nil, "is_agent": true} {
		t.Run(key, func(t *testing.T) {
			user := activeEmployeeRecord("0")
			user[key] = value
			expectEmployeeError(t, activeEmployeeClient(t, user, nil), ErrEmployeeDenied)
		})
	}
}

func expectEmployeeError(t *testing.T, c *Client, want error) {
	t.Helper()
	got, err := c.LookupActiveEmployee(t.Context(), "ou_test")
	if got != nil || !errors.Is(err, want) || err.Error() != want.Error() {
		t.Fatalf("lookup = %+v, %v, want nil, %v", got, err, want)
	}
}

func TestLookupActiveEmployeeDoesNotReturnPartialDataOrRawErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		dept bool
		code int
		body string
		want error
	}{
		{"no-access", false, 400, `{"code":41050,"msg":"private"}`, ErrEmployeeDenied},
		{"unknown", false, 400, `{"code":41012,"msg":"private"}`, ErrEmployeeDenied},
		{"error", false, 503, "private", ErrEmployeeUnavailable},
		{"malformed", false, 200, "private", ErrEmployeeUnavailable},
		{"dept-no-access", true, 403, `{"code":40004,"msg":"private"}`, ErrEmployeeDenied},
		{"dept-changed", true, 200, `{"code":0,"data":{"department":{"open_department_id":"od-other","name":"private","status":{"is_deleted":false}}}}`, ErrEmployeeDenied},
		{"dept-deleted", true, 200, `{"code":0,"data":{"department":{"open_department_id":"od-bb","name":"private","status":{"is_deleted":true}}}}`, ErrEmployeeDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.PathValue("id") == "od-aa" {
					_, _ = w.Write([]byte(`{"code":0,"data":{"department":{"open_department_id":"od-aa","name":"private","status":{"is_deleted":false}}}}`))
					return
				}
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			})
			if tc.dept {
				expectEmployeeError(t, activeEmployeeClient(t, activeEmployeeRecord("od-aa", "od-bb"), h), tc.want)
			} else {
				expectEmployeeError(t, activeEmployeeClient(t, h, nil), tc.want)
			}
		})
	}
}

func TestLookupActiveEmployeeNoCredentialRedirect(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/tenant_access_token/internal") {
			t.Error("followed redirect")
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	defer s.Close()
	client := NewClient(s.URL, "app", "test-secret", s.Client())
	expectEmployeeError(t, client, ErrEmployeeUnavailable)
	if client.HTTP.CheckRedirect != nil {
		t.Fatal("changed shared HTTP client")
	}
}

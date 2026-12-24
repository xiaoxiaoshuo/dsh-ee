package api_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/api"
	"github.com/hikariming/dsh-ee/server/internal/feishu"
	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

// Uses the same isolated DB and real scope/elevation paths as TestAdminModeMatrix.
type employeeHomeFixture struct {
	apiFixture      *principalFixture
	admin, employee dshClient
	adminID         int64
}

func newEmployeeHomeFixture(t *testing.T) employeeHomeFixture {
	t.Helper()
	return prepareEmployeeHome(t, newPrincipalFixture(t))
}

func prepareEmployeeHome(t *testing.T, f *principalFixture) employeeHomeFixture {
	t.Helper()
	code, body := f.admin.do("GET", "/api/auth/me", nil, nil)
	expect(t, "current user", code, 200, body)
	a := decode[store.User](t, body)
	limit := int64(100000)
	emp := f.user(t, "home-employee", &limit)
	tok := f.token(t, a.ID, "ee_at_home_admin", agentScopes, nil, nil)
	f.token(t, emp.ID, "ee_at_home_user", agentScopes, nil, nil)
	for _, pair := range [][2]string{{"expense-audit", "差旅报销审核助手"}, {"contract-check", "购销合同审查"}, {"crm", "企业 CRM"}, {"grain-buy", "原粮采购议价"}, {"rice-margin", "出米率与加工毛利"}, {"agri-cash", "收粮季资金测算"}, {"employee-onboarding", "入职顾问"}, {"restricted-only", "受限项目示例"}} {
		req := map[string]any{"kind": "app", "slug": pair[0], "delivery": "auto", "spec": map[string]any{"title": pair[1], "description": "协助处理" + pair[1] + "相关工作", "persona": "你负责" + pair[1] + "，只处理已授权的事项。", "icon": "📋", "starters": []string{"帮我处理" + pair[1]}}}
		if pair[0] == "restricted-only" {
			req["scope"] = map[string]any{"departments": []string{"restricted"}}
		}
		if pair[0] == "employee-onboarding" {
			req["delivery"] = "optional"
		}
		code, body = f.admin.do("POST", "/api/hub", req, nil)
		expect(t, pair[0], code, 201, body)
	}
	code, body = f.admin.do("POST", "/api/kb", map[string]any{"slug": "home-wiki", "title": "员工制度", "description": "制度资料"}, nil)
	expect(t, "create kb", code, 201, body)
	return employeeHomeFixture{f, dshClient{t: t, base: f.ts.URL, token: "ee_at_home_admin"}, dshClient{t: t, base: f.ts.URL, token: "ee_at_home_user"}, tok.ID}
}

func (h employeeHomeFixture) elevate(t *testing.T) {
	code, body := h.apiFixture.elevate(t, h.apiFixture.admin, h.adminID, "admin-password-123", 1)
	expect(t, "elevate", code, 200, body)
}

func TestDshHomeSidebarIdentity(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	ctx := t.Context()
	st := h.apiFixture.st
	emp, err := st.GetUserByUsername(ctx, "home-employee")
	if err != nil {
		t.Fatal(err)
	}
	name := "李清"
	if err := st.UpdateUser(ctx, emp.ID, store.UserPatch{DisplayName: &name}); err != nil {
		t.Fatal(err)
	}
	check := func(d dshClient, wantUser, wantName string, admin, manager bool) {
		t.Helper()
		code, body, head := d.do("GET", "/api/dsh/whoami", nil, nil)
		expect(t, "sidebar identity", code, 200, body)
		got := decode[map[string]any](t, body)
		if got["username"] != wantUser || got["home_admin"] != admin || got["home_manager"] != manager || (wantName != "" && got["display_name"] != wantName) {
			t.Errorf("unexpected sidebar identity username=%v name=%v admin=%v manager=%v", got["username"], got["display_name"], got["home_admin"], got["home_manager"])
		}
		if head.Get("Cache-Control") != "private, no-store" {
			t.Error("identity must not be cached")
		}
		code, body, _ = d.do("GET", "/api/dsh/home", nil, nil)
		expect(t, "home role", code, 200, body)
		if decode[map[string]any](t, body)["manage"] != manager {
			t.Error("sidebar and homepage report different roles")
		}
	}
	check(h.employee, emp.Username, name, false, false)
	check(h.admin, "admin", "", true, false)
	h.elevate(t)
	check(h.admin, "admin", "", true, true)
	check(h.employee, emp.Username, name, false, false)
}

func TestDshHomeDepartmentPreview(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	type response struct {
		Manage      bool
		NeedsAdmin  bool `json:"needs_admin"`
		Fallback    bool `json:"duty_fallback"`
		Relay       string
		Department  string
		Departments []struct{ ID string }
		Cards       []struct{ Name, Reason string }
		Addable     []string
		Answers     []int
	}
	get := func(client dshClient, id string, want int) response {
		t.Helper()
		code, b, _ := client.do("GET", "/api/dsh/home?department="+id, nil, nil)
		expect(t, "department preview", code, want, b)
		if want != 200 {
			return response{}
		}
		return decode[response](t, b)
	}
	if x := get(h.employee, "", 200); x.NeedsAdmin || len(x.Departments) != 0 || x.Manage {
		t.Fatalf("unexpected employee selector: %+v", x)
	}
	get(h.employee, "财务", 403)
	get(h.employee, "all", 403)
	for _, selected := range []string{"", "all"} {
		if x := get(h.admin, selected, 200); x.Department != "" || x.Fallback {
			t.Fatal("unassigned administrator should see company recommendations")
		}
	}
	get(h.employee, "member/研发效能部", 403)
	get(h.admin, "member/研发效能部", 403)
	for _, id := range []string{"财务", "采购加工", "销售渠道"} {
		x := get(h.admin, id, 200)
		if x.Manage || !x.NeedsAdmin || x.Department != id || len(x.Departments) != 3 || x.Answers != nil || x.Addable != nil {
			t.Fatalf("unexpected read-only response: %+v", x)
		}
		if x.Fallback || len(x.Cards) == 0 || x.Cards[0].Reason != "职责匹配" || id == "销售渠道" && x.Cards[0].Name != "crm" {
			t.Fatalf("ranking for %s: %+v", id, x.Cards)
		}
	}
	get(h.admin, "品控合规", 400)
	get(h.admin, "restricted", 400)
	for _, path := range []string{"profile", "feishu-sync"} {
		code, b, _ := h.admin.do("POST", "/api/dsh/home/"+path, map[string]any{"version": 0, "department": "品控合规", "confirm": true}, nil)
		expect(t, "preview cannot save", code, 403, b)
	}
	h.elevate(t)
	if x := get(h.admin, "采购加工", 200); !x.Manage || x.NeedsAdmin || len(x.Addable) != 2 || len(x.Answers) != 15 {
		t.Fatalf("expected editor: %+v", x)
	}
	code, b, _ := h.admin.do("POST", "/api/dsh/home/profile", map[string]any{"version": 0, "department": "仓储物流"}, nil)
	expect(t, "add an unrepresented duty", code, 200, b)
	if x := get(h.admin, "仓储物流", 200); !x.Fallback || len(x.Cards) == 0 || x.Relay != "" || x.Department != "仓储物流" {
		t.Fatalf("expected enterprise recommendations under the selected filter: %+v", x)
	}
}

func TestDshHomeMemberDepartments(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	limit := int64(100000)
	_ = h.apiFixture.user(t, "home-other", &limit)
	check := func(client dshClient, show bool) {
		t.Helper()
		code, body, _ := client.do("GET", "/api/dsh/home", nil, nil)
		expect(t, "member departments", code, 200, body)
		view := decode[map[string]any](t, body)
		if !show {
			if view["member_departments"] != nil {
				t.Fatal("unexpected member directory")
			}
			return
		}
		items, ok := view["member_departments"].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("expected a single, deduplicated department, got %v", items)
		}
		d := items[0].(map[string]any)
		if len(d) != 2 || d["id"] != "member/研发效能部" || d["name"] != "研发效能部" {
			t.Fatal("member data must contain names and filter IDs only")
		}
	}
	check(h.admin, false)
	h.elevate(t)
	check(h.employee, false)
	check(h.admin, true)
	code, body, _ := h.admin.do("GET", "/api/dsh/home?department=member%2F研发效能部", nil, nil)
	expect(t, "select member department", code, 200, body)
	if decode[map[string]any](t, body)["department"] != "member/研发效能部" {
		t.Fatal("lost member filter")
	}
	code, body, _ = h.admin.do("GET", "/api/dsh/home?department=member%2F陌生部门", nil, nil)
	expect(t, "unrecognized member department", code, 400, body)
	code, body = h.apiFixture.admin.do("DELETE", fmt.Sprintf("/api/me/tokens/at:%d/elevate", h.adminID), nil, nil)
	expect(t, "end elevation", code, 204, body)
	check(h.admin, false)
}

func TestDshHomeDepartmentPermissions(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	f := h.apiFixture
	code, body := f.admin.do("GET", "/api/admin/roles", nil, nil)
	expect(t, "list roles", code, 200, body)
	var memberID int64
	for _, r := range decodeAs[struct{ Roles []store.Role }](t, body).Roles {
		if r.Code == rbac.RoleMember {
			memberID = r.ID
		}
	}
	for _, tc := range []struct {
		name          string
		permissions   []string
		manager, view bool
	}{
		{"settings", []string{rbac.SettingsManage}, true, false},
		{"stats", []string{rbac.DashboardView}, false, false},
		{"both", []string{rbac.SettingsManage, rbac.DashboardView}, true, true},
		{"directory", []string{rbac.SettingsManage, rbac.UsersView}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limit := int64(100000)
			u := f.user(t, "home-"+tc.name, &limit)
			code, body := f.admin.do("POST", "/api/admin/roles", map[string]any{"code": "home-" + tc.name, "name": tc.name, "permissions": tc.permissions}, nil)
			expect(t, "create role", code, 201, body)
			role := decode[store.Role](t, body)
			code, body = f.admin.do("PUT", fmt.Sprintf("/api/admin/users/%d/roles", u.ID), map[string]any{"role_ids": []int64{memberID, role.ID}}, nil)
			expect(t, "assign role", code, 200, body)
			web := newClient(t, f.ts.URL)
			const password = "employee-password-1"
			code, body = web.do("POST", "/api/auth/login", map[string]string{"username": u.Username, "password": password}, nil)
			expect(t, "login", code, 200, body)
			token := "ee_at_filter_" + tc.name
			tok := f.token(t, u.ID, token, agentScopes, nil, nil)
			code, body = f.elevate(t, web, tok.ID, password, 1)
			expect(t, "management mode", code, 200, body)
			d := dshClient{t: t, base: f.ts.URL, token: token}
			code, body, _ = d.do("GET", "/api/dsh/home", nil, nil)
			expect(t, "department projection", code, 200, body)
			view := decode[map[string]any](t, body)
			if (view["manage"] == true) != tc.manager || (view["member_departments"] != nil) != tc.view {
				t.Fatalf("wrong department access for %s", tc.name)
			}
			want := 403
			if tc.view {
				want = 200
			}
			code, body, _ = d.do("GET", "/api/dsh/home?department=member%2F研发效能部", nil, nil)
			expect(t, "switch member department", code, want, body)
		})
	}
}

func TestDshHomeLifecycle(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	call := func(d dshClient, method, path string, data any, want int) []byte {
		t.Helper()
		status, b, _ := d.do(method, "/api/dsh/"+path, data, nil)
		expect(t, path, status, want, b)
		return b
	}
	type card struct{ Name, Action, Reason string }
	type summary struct {
		Username    string
		Manage      bool
		Gaps        *int
		Cards       []card
		Suggestions []struct{ Name string }
		Departments []struct{ ID string }
		Diagnosis   struct {
			Version, Confirmed int
			Top                string
		}
		Answers []int
		CRM     *struct{ Unread int }
	}
	get := func(d dshClient) summary { return decode[summary](t, call(d, "GET", "home", nil, 200)) }
	plain := get(h.employee)
	if plain.Manage || plain.Gaps != nil || len(plain.Departments) != 0 || len(plain.Cards) != 4 || len(plain.Suggestions) != 3 || plain.CRM != nil || plain.Diagnosis.Top != "" {
		t.Fatalf("unexpected home: %+v", plain)
	}
	if get(h.admin).Manage {
		t.Fatal("admin token must be elevated before profile edits")
	}
	call(h.employee, "GET", "home?department=qa", nil, 403)
	call(h.employee, "POST", "home/profile", map[string]any{"version": 0, "department": "品控合规"}, 403)
	call(h.employee, "POST", "home/feishu-sync", map[string]any{"confirm": true}, 403)
	call(h.employee, "GET", "home/inbox", nil, 403)
	call(h.employee, "POST", "route/ask", map[string]any{"source": "card", "target": "restricted-only"}, 403)
	call(h.employee, "POST", "route/ask", map[string]any{"source": "input", "question": "/expense-audit"}, 400)
	if b := call(h.employee, "POST", "route/ask", map[string]any{"source": "card", "target": "employee-onboarding"}, 200); !strings.Contains(string(b), "enable") {
		t.Fatalf("missing enable: %s", b)
	}
	for _, p := range [][2]string{{"核对本月差旅报销单", "direct"}, {"水稻和大米区别", "clarify"}, {"废旧动力电池怎么回收", "uncovered"}} {
		b := call(h.employee, "POST", "route/ask", map[string]any{"source": "input", "question": p[0]}, 200)
		res := decode[struct {
			Decision string
			Choices  []card
		}](t, b)
		if res.Decision != p[1] || res.Decision == "clarify" && len(res.Choices) != 2 || res.Decision == "direct" && res.Choices[0].Name != "expense-audit" {
			t.Errorf("question %s: %s", p[0], b)
		}
	}
	h.elevate(t)
	adm := get(h.admin)
	if !adm.Manage || adm.CRM == nil || adm.CRM.Unread != 0 || adm.Gaps == nil || *adm.Gaps != 0 {
		t.Fatalf("manager view %+v", adm)
	}
	ans := []int{2, 2, 2, 1, 1, 1, 2, 0, 2, 2, 2, 2, 2, 2, 2}
	call(h.admin, "POST", "home/profile", map[string]any{"version": 0, "answers": ans}, 200)
	call(h.admin, "POST", "home/profile", map[string]any{"version": 0, "answers": ans}, 409)
	call(h.admin, "POST", "home/profile", map[string]any{"version": 1, "department": "品控合规", "staffed": true}, 200)
	adm = get(h.admin)
	if adm.Diagnosis.Top != "cash" || adm.Diagnosis.Version != 2 || adm.Answers[7] != 3 || adm.Cards[0].Reason != "诊断首推" || adm.Cards[0].Name != "agri-cash" {
		t.Fatalf("diagnosis: %+v", adm)
	}
	if len(get(h.employee).Answers) > 0 {
		t.Error("raw answers leaked to employee")
	}
	b := call(h.employee, "POST", "route/ask", map[string]any{"source": "input", "question": "废旧动力电池怎么回收"}, 200)
	res := decode[struct {
		CRM   struct{ ID int64 }
		Bases []struct{ ID int64 }
	}](t, b)
	if len(res.Bases) != 1 || res.CRM.ID < 1 {
		t.Fatalf("wrong recipients: %s", b)
	}
	req := map[string]any{"question": "废旧动力电池怎么回收", "request_id": "idempotency-demo-01", "base_id": res.Bases[0].ID, "crm_id": res.CRM.ID}
	call(h.employee, "POST", "route/escalate", req, 400)
	req["confirm"] = true
	req["base_id"] = 99999
	call(h.employee, "POST", "route/escalate", req, 403)
	req["base_id"] = res.Bases[0].ID
	for range 2 {
		call(h.employee, "POST", "route/escalate", req, 200)
	}
	req["question"] = "下雪天如何保养电池"
	call(h.employee, "POST", "route/escalate", req, 409)
	if x := get(h.admin); x.CRM.Unread != 1 || *x.Gaps != 1 {
		t.Fatalf("duplicate or missing: %+v", x)
	}
	code, gaps := h.apiFixture.admin.do("GET", fmt.Sprintf("/api/kb/%d/gaps", res.Bases[0].ID), nil, nil)
	expect(t, "gaps", code, 200, gaps)
	if !strings.Contains(string(gaps), "废旧动力电池") || !strings.Contains(string(gaps), `"count":1`) {
		t.Fatalf("gap lost or counted twice: %s", gaps)
	}
	inbox := decode[struct{ Items []struct{ ID int64 } }](t, call(h.admin, "GET", "home/inbox", nil, 200))
	if len(inbox.Items) != 1 {
		t.Fatal("missing inbox item")
	}
	note := map[string]any{"id": inbox.Items[0].ID}
	call(h.employee, "POST", "home/inbox/read", note, 403)
	call(h.admin, "POST", "home/inbox/read", note, 200)
	if get(h.admin).CRM.Unread != 0 {
		t.Error("read receipt not applied")
	}
}

func TestDshHomeKnowledgeVisibility(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	admin := h.apiFixture.admin
	create := func(name, title string, private bool) {
		data := map[string]any{"slug": name, "title": title}
		if private {
			data["scope"] = map[string]any{"departments": []string{"高管办公室"}}
		}
		code, b := admin.do("POST", "/api/kb", data, nil)
		expect(t, "new kb", code, 201, b)
		id := decode[struct{ ID int64 }](t, b).ID
		code, b = admin.upload("/api/kb/"+itoa(id)+"/docs", map[string]string{"title": title, "markdown": "# " + title + "\n\n" + title + "的最新规定在行政部。\n"}, nil)
		expect(t, "upload", code, 201, b)
	}
	create("staff-bus", "通勤班车站点", false)
	create("office-private", "股东分红方案", true)
	ask := func(text string) string {
		code, b, _ := h.employee.do("POST", "/api/dsh/route/ask", map[string]any{"source": "input", "question": text}, nil)
		expect(t, text, code, 200, b)
		return string(b)
	}
	if b := ask("通勤班车站点"); !strings.Contains(b, `"decision":"direct"`) || !strings.Contains(b, `"name":"kb-qa"`) {
		t.Fatalf("no KB route for readable document: %s", b)
	}
	if b := ask("股东分红方案"); !strings.Contains(b, `"decision":"uncovered"`) || strings.Contains(b, "股东分红") || strings.Contains(b, "kb-qa") {
		t.Fatalf("restricted KB affected routing: %s", b)
	}
	if b := ask("你好！"); !strings.Contains(b, `"decision":"general"`) || strings.Contains(b, "crm") {
		t.Fatalf("greeting escalated: %s", b)
	}
	h.elevate(t)
	code, body, _ := h.admin.do("GET", "/api/dsh/home", nil, nil)
	expect(t, "admin home", code, 200, body)
	if !strings.Contains(string(body), `"gaps":0`) {
		t.Fatalf("routing created gaps without consent: %s", body)
	}
}

func TestDshHomeDependencyActions(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	create := func(spec map[string]any) int64 {
		code, b := h.apiFixture.admin.do("POST", "/api/hub", spec, nil)
		expect(t, "new dependency", code, 201, b)
		return decode[struct{ Asset struct{ ID int64 } }](t, b).Asset.ID
	}
	up := newFakeMCP(t)
	connectionID := create(map[string]any{"kind": "connection", "slug": "pay-oa", "delivery": "auto", "secret": "up-secret",
		"spec": map[string]any{"title": "员工 OA", "type": "mcp", "url": up.URL,
			"auth": map[string]any{"type": "bearer"}, "user_auth": map[string]any{"mode": "user_secret", "header": "X-User-Token", "hint": "员工个人凭据"}},
	})
	create(map[string]any{"kind": "skill", "slug": "private-regulatory", "delivery": "optional", "scope": map[string]any{"departments": []string{"审核组"}},
		"spec": map[string]any{"title": "仅审核组工具", "description": "核对内部数据", "body": "内部口径"}})
	for _, tc := range []struct{ slug, dep, field, want string }{
		{"application-forms", "pay-oa", "connections", "authorize"},
		{"regulatory-report", "private-regulatory", "skills", "request"},
	} {
		id := create(map[string]any{"kind": "app", "slug": tc.slug, "delivery": "auto", "scope": map[string]any{"all": true},
			"spec": map[string]any{"title": "报表助手", "description": "按制度核对报表", "persona": "整理报表", tc.field: []string{tc.dep}}})
		code, b, _ := h.employee.do("POST", "/api/dsh/route/ask", map[string]any{"source": "card", "target": tc.slug}, nil)
		expect(t, "recheck card", code, 200, b)
		result := decode[struct {
			Choices []struct {
				Action string
				ID     int64 `json:"target_id"`
			}
		}](t, b)
		if tc.want == "authorize" {
			id = connectionID
		}
		if id == 0 || len(result.Choices) != 1 || result.Choices[0].Action != tc.want || result.Choices[0].ID != id ||
			strings.Contains(string(b), "private-regulatory") || strings.Contains(string(b), "up-secret") || strings.Contains(string(b), "仅审核组工具") {
			t.Fatalf("wrong destination or leaked dependency: %s", b)
		}
	}
}

func TestDshHomeConcurrentChanges(t *testing.T) {
	h := newEmployeeHomeFixture(t)
	ctx := t.Context()
	st := h.apiFixture.st
	code, b := h.apiFixture.admin.do("GET", "/api/auth/me", nil, nil)
	expect(t, "admin", code, 200, b)
	actor := decode[store.User](t, b).ID
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			next := store.HomeProfile{Version: 1}
			next.Answers[7] = i + 1
			<-start
			results <- st.SaveHomeProfile(ctx, next, actor)
		}()
	}
	close(start)
	a, bErr := <-results, <-results
	if !(a == nil && errors.Is(bErr, store.ErrConflict) || bErr == nil && errors.Is(a, store.ErrConflict)) {
		t.Fatalf("expected one winner and one version conflict, got %v / %v", a, bErr)
	}
	type result struct {
		id  int64
		err error
	}
	saved := make(chan result, 6)
	for range cap(saved) {
		go func() {
			id, err := st.CreateHomeReferral(ctx, store.HomeReferral{RequestID: "unique-question-token", UserID: actor, Question: "同一次提交", CRMAssetID: 42})
			saved <- result{id, err}
		}()
	}
	var first int64
	for range cap(saved) {
		r := <-saved
		if r.err != nil || r.id <= 0 || first != 0 && first != r.id {
			t.Errorf("inconsistent insert: %+v", r)
		}
		first = r.id
	}
	if n, err := st.HomeUnread(ctx, 42); err != nil || n != 1 {
		t.Errorf("got %d unread: %v", n, err)
	}
}

func TestDshHomeFeishuSync(t *testing.T) {
	idp := newFakeIdP(t)
	contacts := &fakeFeishuContacts{base: idp.Config.Handler, department: feishu.Department{ID: "dep-sell", Name: "销售部"}, users: []feishu.User{
		{OpenID: "ou-home", Name: "测试主管", Email: "lead@example.com", DepartmentIDs: []string{"dep-sell"}},
	}}
	idp.Config.Handler = contacts
	h := prepareEmployeeHome(t, newPrincipalFixtureWith(t, func(opts *api.Options) { opts.OIDCClient = idp.Client() }))
	code, body := h.apiFixture.admin.do("PUT", "/api/admin/auth/oidc", map[string]any{
		"enabled": true, "preset": "feishu", "name": "飞书", "issuer": idp.URL, "clientId": "dsh-ee", "clientSecret": "idp-secret",
		"scopes": "profile email", "usernameClaim": "preferred_username", "nameClaim": "name", "emailClaim": "email",
		"departmentClaim": "department", "groupsClaim": "groups", "autoCreate": true, "feishuApiBase": idp.URL,
	}, nil)
	expect(t, "feishu config", code, 200, body)
	code, body, _ = h.admin.do("GET", "/api/dsh/home?department=dep-sell", nil, nil)
	expect(t, "no sync yet, unknown filter", code, 400, body)
	code, body, _ = h.admin.do("GET", "/api/dsh/home", nil, nil)
	expect(t, "read-only Feishu mode", code, 200, body)
	if v := decode[map[string]any](t, body); v["mode"] != "builtin" || v["needs_admin"] != true || v["departments"] == nil || v["answers"] != nil || v["member_departments"] != nil || v["can_sync_feishu"] != nil {
		t.Fatal("Feishu sign-in alone must not disable built-in duties or expose the member list")
	}
	h.elevate(t)
	code, body, _ = h.admin.do("GET", "/api/dsh/home", nil, nil)
	expect(t, "before first sync", code, 200, body)
	if v := decode[map[string]any](t, body); v["mode"] != "builtin" || v["can_sync_feishu"] != true || v["member_departments"] == nil {
		t.Fatal("expected sync button alongside built-in and member filters")
	}
	code, body, _ = h.admin.do("POST", "/api/dsh/home/profile", map[string]any{"version": 0, "department": "品控合规"}, nil)
	expect(t, "can save before sync", code, 200, body)
	syncDir := func(confirm bool, want int) {
		code, b, _ := h.admin.do("POST", "/api/dsh/home/feishu-sync", map[string]any{"confirm": confirm}, nil)
		expect(t, "home sync", code, want, b)
	}
	syncDir(false, 400)
	syncDir(true, 200)
	check := func() {
		code, b, _ := h.admin.do("GET", "/api/dsh/home?department=dep-sell", nil, nil)
		expect(t, "select synced department", code, 200, b)
		if !strings.Contains(string(b), `"mode":"feishu"`) || !strings.Contains(string(b), "销售部") || strings.Contains(string(b), "测试主管") || strings.Contains(string(b), "addable") {
			t.Fatalf("home returned unexpected directory: %s", b)
		}
	}
	check()
	code, body, _ = h.admin.do("POST", "/api/dsh/home/profile", map[string]any{"version": 1, "department": "仓储物流"}, nil)
	expect(t, "block built-in edit", code, 400, body)
	contacts.users = nil
	contacts.department = feishu.Department{ID: "empty", Name: "空组织"}
	syncDir(true, 502)
	check()
	code, body = h.apiFixture.admin.do("DELETE", fmt.Sprintf("/api/me/tokens/at:%d/elevate", h.adminID), nil, nil)
	expect(t, "end elevation", code, 204, body)
	code, body, _ = h.admin.do("GET", "/api/dsh/home?department=dep-sell", nil, nil)
	expect(t, "read-only cannot select synced department", code, 403, body)
	code, body, _ = h.admin.do("GET", "/api/dsh/home", nil, nil)
	expect(t, "read-only after sync", code, 200, body)
	if v := decode[map[string]any](t, body); v["mode"] != "feishu" || v["departments"] != nil || v["member_departments"] != nil || v["answers"] != nil || v["can_sync_feishu"] != nil {
		t.Fatal("read-only view leaked organization data")
	}
}

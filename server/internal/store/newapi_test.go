package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
)

func newAPIProvider(t *testing.T, s *Store, name, vendor string, priority int) *Provider {
	t.Helper()
	p := &Provider{Name: name, Vendor: vendor, BaseURL: "https://example.org/Team/v1", APIKeyEnc: []byte{}, Enabled: true, Priority: priority}
	if err := s.CreateProvider(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestNewAPIBindingJSON(t *testing.T) {
	b := NewAPIBinding{ProviderID: 1, UserID: 17, NewAPIUserID: 53, TokenID: 4, Username: "17",
		BaseURL: "https://example.org/Team/v1", KeyEnc: []byte("ciphertext")}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(t, raw, []byte(`{"provider_id":1,"user_id":17,"new_api_user_id":53,"token_id":4,"username":"17","updated_at":"0001-01-01T00:00:00Z"}`)) {
		t.Fatal("绑定信息不应序列化地址或密文")
	}
}

func TestNewAPIBindingLifecycle(t *testing.T) {
	ctx := t.Context()
	s := openTokenTestStore(t)
	u := tokenTestUser(t, s, false)
	bot := tokenTestUser(t, s, true)
	p := newAPIProvider(t, s, "new-1", VendorNewAPI, 1)
	other := newAPIProvider(t, s, "new-2", VendorNewAPI, 2)
	shared := newAPIProvider(t, s, "shared", "custom", 1)
	b := NewAPIBinding{ProviderID: p.ID, UserID: u.ID, NewAPIUserID: 28, TokenID: 18, BaseURL: p.BaseURL, KeyEnc: []byte("first")}

	for _, mutate := range []func(*NewAPIBinding){
		func(v *NewAPIBinding) { v.NewAPIUserID = 0 },
		func(v *NewAPIBinding) { v.TokenID = 0 },
		func(v *NewAPIBinding) { v.KeyEnc = nil },
		func(v *NewAPIBinding) { v.Username = "not-the-id" },
		func(v *NewAPIBinding) { v.UserID = bot.ID },
		func(v *NewAPIBinding) { v.ProviderID = shared.ID },
		func(v *NewAPIBinding) { v.BaseURL = "https://example.org/team/v1" },
	} {
		bad := b
		mutate(&bad)
		if err := s.PutNewAPIBinding(ctx, &bad); !errors.Is(err, ErrConflict) {
			t.Fatalf("应拒绝无效绑定，得到 %v", err)
		}
	}
	if err := s.PutNewAPIBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if b.Username != strconv.FormatInt(u.ID, 10) || b.UpdatedAt.IsZero() {
		t.Fatal("保存时没有生成用户名或更新时间")
	}
	second := b
	second.ProviderID = other.ID
	if err := s.PutNewAPIBinding(ctx, &second); err != nil {
		t.Fatalf("不同供应商各自有独立的用户和令牌编号：%v", err)
	}
	b.TokenID++
	b.KeyEnc = []byte("second")
	if err := s.PutNewAPIBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	reassigned := b
	reassigned.NewAPIUserID++
	if err := s.PutNewAPIBinding(ctx, &reassigned); !errors.Is(err, ErrConflict) {
		t.Fatalf("不能把轮换变成跨账号改绑：%v", err)
	}
	get, err := s.GetNewAPIBinding(ctx, p.ID, u.ID)
	if err != nil || get.Username != b.Username || get.NewAPIUserID != b.NewAPIUserID || get.TokenID != b.TokenID ||
		!get.UpdatedAt.Equal(b.UpdatedAt) || get.BaseURL != b.BaseURL || !bytes.Equal(get.KeyEnc, b.KeyEnc) {
		t.Fatalf("轮换后读取错误：%v", err)
	}
	yes, no := true, false
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetNewAPIBinding(ctx, p.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("上游关闭时凭据不应生效：%v", err)
	}
	list, err := s.ListNewAPIBindings(ctx, p.ID)
	if err != nil || len(list) != 1 || list[0].TokenID != b.TokenID || list[0].Username != b.Username || len(list[0].KeyEnc) != 0 {
		t.Fatalf("管理列表应只含指定上游的非密钥信息：%v", err)
	}
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{Enabled: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateUser(ctx, u.ID, UserPatch{Disabled: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutNewAPIBinding(ctx, &b); !errors.Is(err, ErrConflict) {
		t.Fatalf("停用后不能写入新密钥：%v", err)
	}
	if err := s.UpdateUser(ctx, u.ID, UserPatch{Disabled: &no}); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int64{p.ID, other.ID} {
		if _, err := s.GetNewAPIBinding(ctx, pid, u.ID); !errors.Is(err, ErrNotFound) {
			t.Fatalf("复职不应恢复任一供应商的旧密钥：%v", err)
		}
	}
	if err := s.PutNewAPIBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteNewAPIBinding(ctx, p.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteNewAPIBinding(ctx, p.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("重复删除应报告不存在：%v", err)
	}
}

func TestNewAPIBindingProviderChanges(t *testing.T) {
	ctx := t.Context()
	s := openTokenTestStore(t)
	u := tokenTestUser(t, s, false)
	p := newAPIProvider(t, s, "new", VendorNewAPI, 1)
	b := NewAPIBinding{ProviderID: p.ID, UserID: u.ID, NewAPIUserID: 28, TokenID: 18, BaseURL: p.BaseURL, KeyEnc: []byte("first")}
	put := func() {
		t.Helper()
		if err := s.PutNewAPIBinding(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}
	checkDeleted := func() {
		t.Helper()
		var n int
		if err := s.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM newapi_bindings").Scan(&n); err != nil || n != 0 {
			t.Fatalf("数据库仍有旧密钥，数量 %d，错误 %v", n, err)
		}
	}
	put()
	// 模拟其他实例直接更新地址，即使同域只改路径大小写，也不能转发旧凭据。
	changed := "https://example.org/team/v1"
	if _, err := s.DB().ExecContext(ctx, "UPDATE providers SET base_url = ? WHERE id = ?", changed, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetNewAPIBinding(ctx, p.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("未拦截地址不匹配：%v", err)
	}
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{BaseURL: &p.BaseURL}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{BaseURL: &changed}); err != nil {
		t.Fatal(err)
	}
	checkDeleted()
	b.BaseURL = changed
	put()
	vendor := "custom"
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{Vendor: &vendor}); err != nil {
		t.Fatal(err)
	}
	checkDeleted()
	if err := s.UpdateProvider(ctx, p.ID, ProviderPatch{Vendor: &p.Vendor}); err != nil {
		t.Fatal(err)
	}
	put()
	if err := s.DeleteProvider(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	checkDeleted()
}

func TestNewAPIBindingConcurrentOwners(t *testing.T) {
	ctx := t.Context()
	a, b := ephemeralTestStores(t)
	p := newAPIProvider(t, a, "new", VendorNewAPI, 1)
	u1 := tokenTestUser(t, a, false)
	u2 := &User{Username: "employee-2"}
	if err := a.CreateUser(ctx, u2); err != nil {
		t.Fatal(err)
	}
	for _, clash := range []string{"user", "token"} {
		x := NewAPIBinding{ProviderID: p.ID, UserID: u1.ID, NewAPIUserID: 1, TokenID: 10, BaseURL: p.BaseURL, KeyEnc: []byte("key-a")}
		y := NewAPIBinding{ProviderID: p.ID, UserID: u2.ID, NewAPIUserID: 2, TokenID: 20, BaseURL: p.BaseURL, KeyEnc: []byte("key-b")}
		if clash == "user" {
			y.NewAPIUserID = x.NewAPIUserID
		} else {
			y.TokenID = x.TokenID
		}
		start := make(chan struct{})
		done := make(chan error, 2)
		go func() { <-start; done <- a.PutNewAPIBinding(ctx, &x) }()
		go func() { <-start; done <- b.PutNewAPIBinding(ctx, &y) }()
		close(start)
		first, second := <-done, <-done
		if first != nil {
			first, second = second, first
		}
		if first != nil || !errors.Is(second, ErrDuplicate) {
			t.Fatalf("%s 冲突时应只有一次写入成功：%v, %v", clash, first, second)
		}
		list, err := a.ListNewAPIBindings(ctx, p.ID)
		if err != nil || len(list) != 1 {
			t.Fatalf("并发写入数量异常：%d, %v", len(list), err)
		}
		winner := x
		if list[0].UserID == y.UserID {
			winner = y
		}
		got, err := b.GetNewAPIBinding(ctx, p.ID, winner.UserID)
		if err != nil || !bytes.Equal(got.KeyEnc, winner.KeyEnc) || got.TokenID != winner.TokenID || got.NewAPIUserID != winner.NewAPIUserID {
			t.Fatalf("并发写入串户：%v", err)
		}
		if err := a.DeleteNewAPIBinding(ctx, p.ID, winner.UserID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNewAPIBindingCleanup(t *testing.T) {
	ctx := t.Context()
	a, b := ephemeralTestStores(t)
	u := tokenTestUser(t, a, false)
	p := newAPIProvider(t, a, "new", VendorNewAPI, 10)
	binding := NewAPIBinding{ProviderID: p.ID, UserID: u.ID, NewAPIUserID: 28, TokenID: 18, BaseURL: p.BaseURL, KeyEnc: []byte("first")}
	if err := a.PutNewAPIBinding(ctx, &binding); err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	// 模拟清理步骤失败，主记录的更新、删除也要回滚。
	if _, err := a.DB().ExecContext(ctx, "RENAME TABLE newapi_bindings TO saved_bindings"); err != nil {
		t.Fatal(err)
	}
	if err := a.UpdateUser(ctx, u.ID, UserPatch{Disabled: &yes}); err == nil {
		t.Fatal("清理失败却提交了停用")
	}
	if err := a.DeleteProvider(ctx, p.ID); err == nil {
		t.Fatal("清理失败却提交了删除")
	}
	if _, err := a.DB().ExecContext(ctx, "RENAME TABLE saved_bindings TO newapi_bindings"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetNewAPIBinding(ctx, p.ID, u.ID); err != nil {
		t.Fatalf("回滚后原有绑定应可用：%v", err)
	}

	// 先写入时，随后停用会清理绑定。先停用时，写入必须被拒绝。
	start := make(chan struct{})
	put := make(chan error, 1)
	disable := make(chan error, 1)
	binding.TokenID++
	go func() { <-start; put <- a.PutNewAPIBinding(ctx, &binding) }()
	go func() { <-start; disable <- b.UpdateUser(ctx, u.ID, UserPatch{Disabled: &yes}) }()
	close(start)
	pe, de := <-put, <-disable
	if de != nil || (pe != nil && !errors.Is(pe, ErrConflict)) {
		t.Fatalf("停用与轮换并发异常：%v, %v", de, pe)
	}
	if err := a.UpdateUser(ctx, u.ID, UserPatch{Disabled: &no}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetNewAPIBinding(ctx, p.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("停用并发时遗留旧令牌：%v", err)
	}
	if err := a.PutNewAPIBinding(ctx, &binding); err != nil {
		t.Fatal(err)
	}
	if err := a.PurgeUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := b.DeleteNewAPIBinding(ctx, p.ID, u.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("清理示例账号不应残留密钥：%v", err)
	}
}

func TestNewAPIExclusiveModel(t *testing.T) {
	ctx := t.Context()
	s := openTokenTestStore(t)
	create := func(name, vendor string, priority int) *Provider {
		t.Helper()
		p := newAPIProvider(t, s, name, vendor, priority)
		if err := s.CreateModel(ctx, &Model{ProviderID: p.ID, Enabled: true, Name: "model", UpstreamModel: name, DisplayName: name}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	shared := create("shared", "custom", 1)
	backup := create("backup", "custom", 2)
	check := func(want ...*Provider) {
		t.Helper()
		rows, err := s.ModelCandidates(ctx, "model")
		if err != nil || len(rows) != len(want) {
			t.Fatalf("线路数 %d，期望 %d：%v", len(rows), len(want), err)
		}
		for i, row := range rows {
			if row.Provider.ID != want[i].ID || row.UpstreamModel != want[i].Name {
				t.Fatalf("第 %d 条线路不匹配", i)
			}
		}
		models, err := s.PublicModels(ctx)
		if err != nil || len(models) != 1 || models[0].OwnedBy != want[0].Name || models[0].DisplayName != want[0].Name {
			t.Fatalf("公开能力与实际路由不一致：%v", err)
		}
	}
	check(shared, backup)
	slower := create("new-2", VendorNewAPI, 51)
	first := create("new-1", VendorNewAPI, 50)
	check(first)
	no := false
	if err := s.UpdateProvider(ctx, first.ID, ProviderPatch{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	check(slower)
	if err := s.UpdateProvider(ctx, slower.ID, ProviderPatch{Enabled: &no}); err != nil {
		t.Fatal(err)
	}
	check(shared, backup)
}

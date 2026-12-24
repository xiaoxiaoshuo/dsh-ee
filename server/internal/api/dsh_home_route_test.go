package api

import (
	"errors"
	"strings"
	"testing"

	"github.com/hikariming/dsh-ee/server/internal/feishu"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

// Regression examples, not a production precision estimate. Do not add
// starters that merely echo these questions to the catalog.
func TestHomeRouteExamples(t *testing.T) {
	c := homeCatalog{}
	for _, item := range [][2]string{
		{"expense-audit", "差旅费用核对"}, {"contract-review", "采购合同复核"},
		{"agri-cash", "旺季资金计划"}, {"grain-buy", "原粮采购"},
		{"rice-margin", "出米率与成本核算"}, {"ar-check", "票款核对"},
		{"wms", "库存预警"}, {"crm", "客户跟进"}, {"hr", "入职顾问"},
		{"repair", "IT 服务台"}, {"weekly", "本周工作总结"}, {"excel", "表格分析"},
		{kbQAName, "知识问答"},
	} {
		c.cards = append(c.cards, homeCard{Name: item[0], Title: item[1], Action: "open"})
	}
	cases := []struct{ question, want string }{
		{"酒店住宿费超标了，帮我核对一下", "expense-audit"},
		{"上周出差补贴怎么算", "expense-audit"},
		{"对方给的违约条款合理吗", "contract-review"},
		{"秋收时提前付货款会留下多大资金缺口", "agri-cash"},
		{"本季度现金流够吗", "agri-cash"},
		{"帮忙估一下这批稻谷的采购价格", "grain-buy"},
		{"这批货出米率偏低，成本会涨多少", "rice-margin"},
		{"找找三个月没有回款的客户", "ar-check"},
		{"应收账款账龄怎么看", "ar-check"},
		{"东区仓库要不要补货", "wms"},
		{"明天去做客户拜访，帮我准备资料", "crm"},
		{"找一份新员工的首日指南", "hr"},
		{"办公室又有网络故障", "repair"},
		{"写一份周报给负责人", "weekly"},
		{"怎么做透视表", "excel"},
		{"比较一下原粮和大米的价格", "clarify"},
		{"差旅和发票都想核对", "clarify"},
		{"锂电池回收需要哪些资质", "uncovered"},
		{"给厂房屋顶装光伏有什么条件", "uncovered"},
		{"怎么选择茶叶的包装", "uncovered"},
	}
	for _, tc := range cases {
		t.Run(tc.question, func(t *testing.T) {
			got := c.route(tc.question, false)
			switch tc.want {
			case "uncovered":
				if got.Decision != "uncovered" || len(got.Choices) != 0 {
					t.Fatalf("unexpected routing: %+v", got)
				}
			case "clarify":
				if got.Decision != "clarify" || len(got.Choices) != 2 {
					t.Fatalf("expected two choices, got %+v", got)
				}
			default:
				if got.Decision != "direct" || len(got.Choices) != 1 || got.Choices[0].Name != tc.want {
					t.Fatalf("want %s, got %+v", tc.want, got)
				}
			}
		})
	}
	if got := c.route("厂内班车的停靠点", true); got.Decision != "direct" || got.Choices[0].Name != kbQAName {
		t.Fatalf("readable evidence ignored: %+v", got)
	}
	if got := c.route("你好！", false); got.Decision != "general" {
		t.Fatalf("greeting routed to enterprise: %+v", got)
	}
}

func TestHomeRankingAndPermissions(t *testing.T) {
	cards := []homeCard{
		{Name: "empty", Title: "采购合同", Kind: "app", Action: "request", featured: true},
		{Name: "cash", Title: "现金流分析", Kind: "skill", Action: "open", starters: []string{"@文件", "/bad", "如何估算本月净流入？"}},
		{Name: "a", Title: "仓储助理", Kind: "expert", Action: "open"},
		{Name: "b", Title: "原粮分拣", Kind: "app", Action: "authorize"},
		{Name: "c", Title: "会计核算", Kind: "app", Action: "open"},
		{Name: "d", Title: "客户跟进", Kind: "app", Action: "open"},
	}
	top, tips, _ := homeRank(cards, "采购加工", homeDiagnosis{Top: "cash"})
	if len(top) != 4 || top[0].Name != "cash" || top[0].Reason != "诊断首推" || len(tips) != 3 || tips[0].Text != "如何估算本月净流入？" {
		t.Fatalf("%+v %+v", top, tips)
	}
	for _, tip := range tips {
		if tip.Name == "empty" || tip.Name == "b" {
			t.Errorf("unusable suggestion %s", tip.Name)
		}
	}
	for _, card := range top[1:] {
		if card.Reason == "诊断首推" {
			t.Errorf("multiple priority labels: %+v", top)
		}
	}
	_, _, hint := homeRank(cards, "财务", homeDiagnosis{})
	if strings.Contains(hint, "原粮") {
		t.Error("irrelevant rice workflow")
	}
}

func TestHomeDutyRanking(t *testing.T) {
	cards := []homeCard{
		{Name: "travel", Title: "旅行规划", Kind: "expert", Action: "open", featured: true, tags: "旅行预算"},
		{Name: "code", Title: "代码审查", Kind: "expert", Action: "open", featured: true, Description: "查看代码仓库", starters: []string{"客户库存和财务系统"}},
		{Name: "finance", Title: "财务会计专家", Kind: "expert", Action: "open"},
		{Name: "contract", Title: "合同审查", Kind: "expert", Action: "open", Description: "采购合同风险核对", tags: "客户", featured: true},
		{Name: "sales", Title: "客户拜访", Kind: "expert", Action: "open"},
		{Name: "shop", Title: "商家经营", Kind: "expert", Action: "open", Description: "管理库存和配送"},
		{Name: "it-service", Title: "IT 服务台", Kind: "expert", Action: "open"},
		{Name: "onboarding", Title: "入职顾问", Kind: "expert", Action: "open"},
	}
	for dept, want := range map[string]string{
		"财务": "finance", "采购加工": "contract", "销售渠道": "sales", "品控合规": "contract", "仓储物流": "shop",
		"研发效能部": "code", "IT 部": "it-service", "信息技术部": "it-service", "人力资源部": "onboarding", "法务部": "contract",
	} {
		top, tips, _ := homeRank(cards, dept, homeDiagnosis{})
		if len(top) == 0 || len(tips) == 0 || top[0].Name != want || top[0].Reason != "职责匹配" || tips[0].Name != want {
			t.Errorf("%s: got %+v, %+v", dept, top, tips)
		}
	}
}

func TestHomeDependencies(t *testing.T) {
	parent := &store.Asset{ID: 9}
	dep := &store.Asset{ID: 4, Kind: store.KindSkill, Delivery: store.DeliveryOptional}
	c := &dshCatalog{assets: map[string]*store.Asset{}}
	names := []string{"same"}
	for _, tc := range []struct {
		spec           assetSpec
		kind, expected string
		visible        bool
	}{
		{assetSpec{Knowledge: names}, store.KindSkill, "request", true},
		{assetSpec{Skills: names}, store.KindSkill, "enable", true},
		{assetSpec{Skills: names}, store.KindSkill, "request", false},
		{assetSpec{Connections: names}, store.KindSkill, "details", true},
		{assetSpec{Skills: names}, "", "details", false},
	} {
		card := homeCard{Action: "open"}
		visible := map[string]*store.Asset{}
		if tc.visible {
			visible["same"] = dep
		}
		homeDependencies(&card, parent, &tc.spec, c, visible, map[string]string{"same": tc.kind}, map[string]bool{"same": true}, nil)
		if card.Action != tc.expected {
			t.Errorf("want %s got %+v", tc.expected, card)
		}
		if tc.expected != "enable" && (card.TargetID != 9 || card.TargetName != "") {
			t.Errorf("disclosed hidden dependency: %+v", card)
		}
	}
	c.assets["same"] = dep
	card := homeCard{Action: "open"}
	homeDependencies(&card, parent, &assetSpec{Connections: names}, c, nil, map[string]string{"same": store.KindConnection}, nil, map[string]dshConnCard{"same": {AssetID: 8, Enabled: true, Auth: "needs_auth"}})
	if card.Action != "authorize" || card.TargetID != 8 {
		t.Fatalf("%+v", card)
	}
}

func TestHomeDiagnosisAndDepartment(t *testing.T) {
	var p store.HomeProfile
	if d := homeScore(p); d.Top != "" || d.Pain != "" || d.Stage != "" || d.Confirmed != 0 {
		t.Fatal(d)
	}
	p.Answers[7] = 1
	if d := homeScore(p); d.Top != "" || d.Stage != "诊断中" || d.Confirmed != 1 {
		t.Fatal(d)
	}
	v := 0
	q := homeProfileChange{Version: &v, Department: homeQuality}
	if _, err := changeHomeProfile(p, q, true); err == nil {
		t.Fatal("Feishu department overwritten")
	}
	n, err := changeHomeProfile(p, q, false)
	if err != nil || n.Version != 1 || n.Answers[7] != 1 {
		t.Fatal(n, err)
	}
	q.Staffed = true
	if _, err := changeHomeProfile(n, q, false); !errors.Is(err, store.ErrConflict) {
		t.Fatal("stale update accepted")
	}
	n, err = changeHomeProfile(p, q, false)
	if err != nil || n.Answers[7] != 3 {
		t.Fatal(n, err)
	}
	for i := range n.Answers {
		n.Answers[i] = 3
	}
	if d := homeScore(n); d.Confirmed != 15 || d.Top != "" || d.Stage != "成熟期" {
		t.Fatal(d)
	}
	dir := homeDirectory(&feishu.Directory{Departments: map[string]string{"0": "Root", "a": "总部", "b": "财务", "c": "财务"}, Parents: map[string]string{"a": "0", "b": "a", "c": "gone"}})
	got := map[string]string{}
	for _, d := range dir {
		got[d.ID] = d.Parent
	}
	if len(dir) != 3 || got["b"] != "a" || got["c"] != "" {
		t.Fatalf("directory=%+v", dir)
	}
}

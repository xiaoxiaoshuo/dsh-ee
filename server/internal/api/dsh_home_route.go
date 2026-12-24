package api

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hikariming/dsh-ee/server/internal/kb"
)

type homeSuggestion struct {
	Text string `json:"text"`
	Name string `json:"name"`
}

var homeDuties = []struct {
	names []string
	terms []string
	relay string
}{
	{[]string{"财务", "会计", "审计"}, []string{"财务", "会计", "成本核算", "审计", "现金流", "应收账", "应付账", "报销", "税务", "票据", "发票", "资金", "对账", "开票", "账期", "垫资", "expense", "invoice", "finance", "agri-cash", "ar-check"}, "票据核对 → 成本核算 → 财务复核"},
	{[]string{"采购", "加工", "生产"}, []string{"采购", "供应商", "询价", "招标", "生产管理", "加工", "原粮", "稻谷", "出米率", "购销", "原料", "procurement", "rice-margin", "grain-buy"}, "采购询价 → 成本核算 → 合同审核"},
	{[]string{"营销", "市场", "销售", "渠道"}, []string{"销售", "营销", "客户", "商机", "拜访", "渠道运营", "回款", "续约", "跟单", "售前", "电商", "crm", "buyer", "renewal", "sales"}, "客户跟进 → 商机核对 → 回款复核"},
	{[]string{"品控", "质量", "合规", "法务"}, []string{"质量管理", "质量检测", "认证审核", "风控", "合规", "法务", "合同", "品控", "质检", "保密协议", "contract", "compliance", "quality"}, "资料核对 → 风险排查 → 合规复核"},
	{[]string{"仓储", "物流"}, []string{"仓储", "仓库管理", "库存", "物流", "入库", "出库", "运输", "配送", "补货", "发货", "inventory", "warehouse", "logistics", "wms"}, "库存核对 → 补货计划 → 运输跟踪"},
	{[]string{"人事", "人力", "行政"}, []string{"招聘", "面试", "入职", "人事", "考勤", "薪酬", "制度", "员工", "hr", "onboarding", "recruit"}, ""},
	{[]string{"信息技术", "信息部", "IT 部", "IT部", "IT服务"}, []string{"服务台", "电脑", "运维", "账号", "信息安全", "网络", "it-service", "helpdesk"}, ""},
	{[]string{"研发", "开发", "技术部"}, []string{"代码", "工程师", "开发", "软件", "编程", "架构", "python", "engineering", "develop"}, ""},
}

func homeRank(cards []homeCard, dept string, d homeDiagnosis) ([]homeCard, []homeSuggestion, string) {
	var duties, risk []string
	relay := ""
	dept = strings.ToUpper(strings.TrimSpace(dept))
	if dept == "IT" {
		dept = "IT部"
	}
	for _, rule := range homeDuties {
		if homeContains(dept, rule.names) {
			duties = rule.terms
			relay = rule.relay
			break
		}
	}
	for _, dim := range homeDimensions {
		if dim.id == d.Top {
			risk = dim.words
		}
	}
	type ranked struct {
		card   homeCard
		weight int
		risk   bool
	}
	list := make([]ranked, 0, len(cards))
	for _, c := range cards {
		label := strings.ToLower(c.Title + " " + c.Name)
		key := label + " " + strings.ToLower(c.tags)
		if strings.HasSuffix(relay, "财务复核") && homeContains(key, []string{"出米率", "rice-margin"}) {
			relay = "原粮折价 → 出米率毛利 → 财务复核"
		}
		// An app's primary purpose should outrank incidental matches in
		// descriptions and expertise. Sample prompts never establish a duty.
		dutyWeight := 0
		if homeContains(label, duties) {
			dutyWeight = 75
		} else if homeContains(key, duties) || homeContains(strings.ToLower(c.Description), duties) {
			dutyWeight = 40
		}
		matchRisk := homeContains(key, risk)
		weight := 0
		switch c.Action {
		case "open":
			weight += 20
		case "enable":
			weight += 5
		}
		if c.featured {
			weight += 30
			c.Reason = "企业精选"
		}
		if c.Kind == "app" || c.Kind == "expert" {
			weight += 10
		}
		c.dutyMatch = dutyWeight > 0
		if c.dutyMatch {
			weight += dutyWeight
			c.Reason = "职责匹配"
		}
		if matchRisk {
			weight += 140
		}
		if c.Reason == "" {
			c.Reason = map[string]string{"app": "企业应用", "expert": "企业专家", "skill": "企业技能", "prompt": "提示词"}[c.Kind]
		}
		list = append(list, ranked{c, weight, matchRisk})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].weight != list[j].weight {
			return list[i].weight > list[j].weight
		}
		return list[i].card.Name < list[j].card.Name
	})
	out := []homeCard{}
	suggestions := []homeSuggestion{}
	seen := map[string]bool{}
	titles := map[string]bool{}
	for _, r := range list {
		c := r.card
		title := strings.TrimSpace(c.Title)
		if seen[c.Name] || len(duties) > 0 && title != "" && titles[title] {
			continue
		}
		seen[c.Name] = true
		titles[title] = true
		if len(out) == 0 && r.risk {
			c.Reason = "诊断首推"
		}
		if len(out) < 4 {
			out = append(out, c)
		}
		if c.Action == "open" && len(suggestions) < 3 {
			text := "使用" + c.Title
			for _, starter := range c.starters {
				if s := strings.TrimSpace(starter); utf8.RuneCountInString(s) <= 100 && validHomeQuestion(s) {
					text = s
					break
				}
			}
			if !slices.ContainsFunc(suggestions, func(s homeSuggestion) bool { return s.Text == text }) {
				suggestions = append(suggestions, homeSuggestion{Text: text, Name: c.Name})
			}
		}
		if len(out) == 4 && len(suggestions) == 3 {
			break
		}
	}
	return out, suggestions, relay
}

// Alias groups only contribute when the employee has a matching published
// capability. They never introduce a capability by a hard-coded slug.
var homeIntents = [][]string{
	{"报销", "差旅", "住宿费", "出差补贴", "expense"},
	{"合同", "协议审查", "违约条款", "contract"},
	{"收粮季", "资金缺口", "垫资", "现金流", "agri-cash"},
	{"出米率", "稻米加工", "大米", "米厂", "rice-margin"},
	{"水稻", "稻谷", "原粮", "粮食采购", "grain-buy"},
	{"发票", "开票", "回款", "应收账款", "ar-check"},
	{"客户拜访", "客户跟进", "客户管理", "商机", "crm", "visit-brief"},
	{"库存", "仓储", "缺货", "补货", "stock-alert"},
	{"绿色认证", "合规自查", "准入清单", "green-cert"},
	{"招聘", "简历", "面试", "recruit"},
	{"电脑故障", "it服务", "网络故障", "工单", "it-help"},
	{"周报", "工作总结", "weekly-report"},
	{"入职", "新员工", "onboarding"},
	{"表格分析", "excel", "透视表", "电子表格"},
	{"会议纪要", "会议记录", "meeting-notes"},
	{"续约", "续费", "renewal"},
}

func homeNormalize(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

type homeMatch struct {
	card  homeCard
	score int
}

func matchHomeCard(c homeCard, q string) int {
	name, title := homeNormalize(c.Name), homeNormalize(c.Title)
	if q == "" {
		return 0
	}
	if q == name || q == title || q == "使用"+title {
		return 100
	}
	for _, s := range c.starters {
		if q == homeNormalize(s) {
			return 99
		}
	}
	if utf8.RuneCountInString(title) >= 2 && strings.Contains(q, title) {
		return 94
	}
	key := strings.ToLower(c.Name) + " " + title + " " + homeNormalize(c.tags)
	score := 0
	for _, group := range homeIntents {
		if !homeContains(q, group) {
			continue
		}
		if homeContains(key, group) {
			score = max(score, 78)
		} else if homeContains(c.Description, group) {
			score = max(score, 40)
		}
	}
	// Unseen task labels still match long contiguous fragments; a single
	// generic character is never enough to auto-launch anything.
	r := []rune(title)
	for n := min(len(r), 5); n >= 2; n-- {
		for i := 0; i <= len(r)-n; i++ {
			part := string(r[i : i+n])
			if strings.Contains(q, part) && !slices.Contains([]string{"助手", "企业", "管理", "查询", "工具", "专家", "分析", "服务", "帮助", "审核", "申请", "办理", "我的"}, part) {
				return max(score, map[int]int{2: 38, 3: 58, 4: 72, 5: 82}[n])
			}
		}
	}
	return score
}

type homeDestination struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}
type homeRoute struct {
	Decision string            `json:"decision"`
	Score    int               `json:"score"` // 0..100 rule points, not a model probability
	Choices  []homeCard        `json:"choices,omitempty"`
	Bases    []homeDestination `json:"bases,omitempty"`
	CRM      *homeDestination  `json:"crm,omitempty"`
}

func (c *homeCatalog) route(question string, knowledgeHit bool) homeRoute {
	q := homeNormalize(question)
	switch q {
	case "你好", "您好", "你好啊", "早上好", "晚上好", "下午好", "谢谢", "再见", "在吗", "你是谁", "hello", "hi", "hey", "thanks":
		return homeRoute{Decision: "general"}
	}
	var choices []homeMatch
	for _, card := range c.cards {
		score := matchHomeCard(card, q)
		if card.Name == kbQAName {
			// The global KB app is not evidence of a covered topic by itself.
			if !knowledgeHit {
				continue
			}
			score = max(score, 69)
		}
		if score >= 35 {
			choices = append(choices, homeMatch{card, score})
		}
	}
	sort.Slice(choices, func(i, j int) bool {
		if choices[i].score != choices[j].score {
			return choices[i].score > choices[j].score
		}
		if (choices[i].card.Action == "open") != (choices[j].card.Action == "open") {
			return choices[i].card.Action == "open"
		}
		return choices[i].card.Name < choices[j].card.Name
	})
	if len(choices) == 0 {
		res := homeRoute{Decision: "uncovered"}
		if c.crm != nil {
			res.CRM = &homeDestination{ID: c.crm.ID, Title: c.crm.Title}
		}
		for _, b := range c.bases {
			res.Bases = append(res.Bases, homeDestination{ID: b.ID, Title: b.Title})
		}
		return res
	}
	best := choices[0]
	res := homeRoute{Decision: "direct", Score: best.score, Choices: []homeCard{best.card}}
	if best.score < 65 || (len(choices) > 1 && best.score-choices[1].score < 12) {
		res.Decision = "clarify"
		if len(choices) > 1 {
			res.Choices = append(res.Choices, choices[1].card)
		}
	}
	return res
}

func validHomeQuestion(q string) bool {
	return q != "" && utf8.RuneCountInString(q) <= 600 && !strings.HasPrefix(q, "/") && !strings.HasPrefix(q, "@") && homeNormalize(q) != ""
}

func (s *Server) routeHomeQuestion(ctx context.Context, v viewer, c *homeCatalog, question string) (homeRoute, error) {
	res := c.route(question, false)
	if res.Decision == "general" || c.byName(kbQAName) == nil || len(c.bases) == 0 || res.Decision == "direct" && res.Score >= 94 {
		return res, nil
	}
	// Never make a search failure look like a missing document. The same document
	// gates apply as in the KB search endpoint. No search log or write on routing.
	query := strings.TrimSpace(strings.TrimRight(question, "？?。！!"))
	query = strings.TrimPrefix(strings.TrimPrefix(query, "请问"), "帮我查一下")
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) < 2 || utf8.RuneCountInString(query) > 200 {
		return res, nil
	}
	hits, err := s.kbSearch(ctx, v, c.bases, nil, nil, query, "all", "", 3)
	if err != nil {
		return homeRoute{}, err
	}
	if hits != nil && slices.ContainsFunc(hits.Hits, func(h kb.Hit) bool { return strings.TrimSpace(h.Snippet) != "" }) {
		return c.route(question, true), nil
	}
	return res, nil
}

func (s *Server) handleDshHomeAsk(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	var req struct {
		Question string `json:"question"`
		Target   string `json:"target"`
		Source   string `json:"source"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if !slices.Contains([]string{"input", "suggestion", "card", "clarify"}, req.Source) ||
		(req.Source == "input") != (req.Target == "") || req.Source == "card" && req.Question != "" || req.Source != "card" && !validHomeQuestion(req.Question) {
		writeErr(w, 400, "请提交普通文本或选择首页入口")
		return
	}
	c, err := s.homeCatalog(r.Context(), v)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	var res homeRoute
	if req.Target != "" {
		card := c.byName(req.Target)
		if card == nil {
			writeErr(w, 403, "此项已下架或不在可用范围")
			return
		}
		res = homeRoute{Decision: "direct", Choices: []homeCard{*card}, Score: 100}
	} else {
		res, err = s.routeHomeQuestion(r.Context(), v, c, req.Question)
		if err != nil {
			s.internalErr(w, r, err)
			return
		}
	}
	writeJSON(w, 200, res)
}

package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/hikariming/dsh-ee/server/internal/feishu"
	"github.com/hikariming/dsh-ee/server/internal/rbac"
	"github.com/hikariming/dsh-ee/server/internal/store"
)

const homeDirectoryKey = "dsh_home_feishu_departments"
const homeQuality = "品控合规"

var homeDepartments = []string{"财务", "采购加工", "销售渠道", "品控合规", "仓储物流"}

type homeDepartment struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
}

func homeDirectory(dir *feishu.Directory) []homeDepartment {
	var out []homeDepartment
	for id, name := range dir.Departments {
		if id == "0" || strings.TrimSpace(name) == "" {
			continue
		}
		parent := dir.Parents[id]
		if parent == "0" || dir.Departments[parent] == "" {
			parent = ""
		}
		out = append(out, homeDepartment{ID: id, Name: name, Parent: parent})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out
}

type homeDiagnosis struct {
	Version   int    `json:"version"`
	Confirmed int    `json:"confirmed"`
	Stage     string `json:"stage,omitempty"`
	Pain      string `json:"pain,omitempty"`
	Top       string `json:"top,omitempty"`
}

var homeDimensions = []struct {
	id, pain string
	words    []string
}{
	{"growth", "渠道与增长放缓", []string{"增长", "复购", "市场", "商机", "客户", "渠道", "拓客", "销售", "商超", "销售额", "crm", "buyer-match"}},
	{"cash", "收粮季资金紧张", []string{"资金", "财务", "回款", "垫资", "现金流", "发票", "应收", "账期", "agri-cash", "ar-check"}},
	{"org", "缺品控合规岗位", []string{"岗位", "审批", "协作", "组织", "人员", "报销", "流程", "招聘", "expense-audit"}},
	{"ops", "出米率与采购损耗", []string{"采购", "原粮", "水分", "折粮", "出米率", "毛利", "加工", "仓储", "库存", "供应商", "rice-margin", "grain-buy"}},
	{"risk", "绿色认证准入", []string{"绿色认证", "风险", "制度", "合规", "合同", "法务", "品控", "监管", "追溯", "green-cert", "contract-check"}},
}

func homeScore(p store.HomeProfile) homeDiagnosis {
	d := homeDiagnosis{Version: p.Version}
	weights := [15]int{1, 1, 1, 2, 2, 1, 1, 2, 1, 2, 1, 1, 2, 1, 1}
	total, worst := 0, 101
	for i, dim := range homeDimensions {
		got, max := 0, 0
		for j := i * 3; j < i*3+3; j++ {
			if p.Answers[j] > 0 {
				d.Confirmed++
				got += p.Answers[j] * weights[j]
				max += 3 * weights[j]
			}
		}
		if max == 0 {
			continue
		}
		score := int(math.Round(100 * float64(got) / float64(max)))
		total += score
		if score < worst {
			worst = score
			d.Top = dim.id
			d.Pain = dim.pain
		}
	}
	// A missing dimension is unknown, not a risk or a fictitious recommendation.
	if d.Confirmed == 0 {
		return d
	}
	if worst == 100 {
		d.Top = ""
		d.Pain = ""
	}
	for i := 0; i < 5; i++ {
		if p.Answers[i*3]+p.Answers[i*3+1]+p.Answers[i*3+2] == 0 {
			d.Stage = "诊断中"
			d.Top = ""
			d.Pain = ""
			return d
		}
	}
	switch avg := int(math.Round(float64(total) / 5)); {
	case avg >= 78:
		d.Stage = "成熟期"
	case avg >= 60:
		d.Stage = "成长期"
	case avg >= 45:
		d.Stage = "转型期"
	default:
		d.Stage = "初创期"
	}
	return d
}

type homeView struct {
	Protocol          int              `json:"protocol"`
	Username          string           `json:"username"`
	Org               string           `json:"org"`
	Mode              string           `json:"mode"`
	Manage            bool             `json:"manage"`
	NeedsAdmin        bool             `json:"needs_admin,omitempty"`
	Department        string           `json:"department"`
	DutyFallback      bool             `json:"duty_fallback,omitempty"`
	Departments       []homeDepartment `json:"departments,omitempty"`
	MemberDepartments []homeDepartment `json:"member_departments,omitempty"`
	CanSyncFeishu     bool             `json:"can_sync_feishu,omitempty"`
	Addable           []string         `json:"addable,omitempty"`
	Diagnosis         homeDiagnosis    `json:"diagnosis"`
	Answers           *[15]int         `json:"answers,omitempty"`
	Cards             []homeCard       `json:"cards"`
	Suggestions       []homeSuggestion `json:"suggestions"`
	Relay             string           `json:"relay,omitempty"`
	Gaps              *int             `json:"gaps,omitempty"`
	KnowledgeID       int64            `json:"knowledge_id,omitempty"`
	CRM               *homeCRM         `json:"crm,omitempty"`
}

type homeCRM struct {
	Name   string `json:"name"`
	Title  string `json:"title"`
	Unread int    `json:"unread"`
}

func (c *homeCatalog) crmManager(v viewer) bool {
	return c.crm != nil && (v.owns(c.crm) || v.access.Has(rbac.PluginsManage))
}

func (s *Server) homeViewer(w http.ResponseWriter, r *http.Request) (viewer, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	v, ok := s.dshAuth(w, r)
	if !ok {
		return viewer{}, false
	}
	if !v.isDSHToken() {
		writeErr(w, http.StatusForbidden, "仅限 DSH 接入插件")
		return viewer{}, false
	}
	return v, true
}

// Enabling Feishu as a login provider does not mean a directory has ever
// been imported. Only a usable, saved tree replaces the built-in filters.
func (s *Server) homeFeishuDirectory(ctx context.Context) (bool, []homeDepartment, error) {
	if _, err := s.feishuConfig(ctx); err != nil {
		return false, nil, nil
	}
	var depts []homeDepartment
	_, err := s.store.GetSettingJSON(ctx, homeDirectoryKey, &depts)
	return true, depts, err
}

// The department selector changes the ranking context, never the user's scope.
func (s *Server) homeContext(ctx context.Context, v viewer, selected string) (homeView, error) {
	p, err := s.store.HomeProfile(ctx)
	if err != nil {
		return homeView{}, err
	}
	h := homeView{Protocol: 1, Username: v.user.Username, Mode: "builtin", Department: v.user.Department, Diagnosis: homeScore(p), Manage: v.access.Has(rbac.SettingsManage)}
	h.NeedsAdmin = !h.Manage && v.accountHas(rbac.SettingsManage)
	var directory []homeDepartment
	if h.Manage || h.NeedsAdmin {
		configured, depts, err := s.homeFeishuDirectory(ctx)
		if err != nil {
			return h, err
		}
		h.CanSyncFeishu = h.Manage && configured
		if len(depts) > 0 {
			h.Mode = "feishu"
			directory = depts
		}
	}
	// An administrator using an ordinary device token may switch the built-in
	// recommendation filter. Directory data and raw answers still require
	// active management permission, as do both write endpoints.
	if !h.Manage && (!h.NeedsAdmin || h.Mode == "feishu") {
		if selected != "" {
			return h, appErr(http.StatusForbidden, "没有切换职责部门的权限")
		}
		return h, nil
	}
	if h.Manage {
		h.Answers = &p.Answers
	}
	if h.Mode == "feishu" {
		h.Departments = directory
	} else {
		active := append(slices.Clone(homeDepartments[:3]), p.Departments...)
		for _, name := range active {
			h.Departments = append(h.Departments, homeDepartment{ID: name, Name: name})
		}
		for _, name := range homeDepartments[3:] {
			if h.Manage && !slices.Contains(active, name) {
				h.Addable = append(h.Addable, name)
			}
		}
		canReadMembers := h.Manage && (v.access.Has(rbac.UsersView) || v.access.Has(rbac.UsersManage) || v.access.Has(rbac.DashboardView))
		if canReadMembers {
			names, err := s.store.HomeMemberDepartments(ctx)
			if err != nil {
				return h, err
			}
			for _, name := range names {
				h.MemberDepartments = append(h.MemberDepartments, homeDepartment{ID: "member/" + name, Name: name})
			}
		}
		if strings.HasPrefix(selected, "member/") {
			if !canReadMembers {
				return h, appErr(http.StatusForbidden, "没有查看成员部门的权限")
			}
			if !slices.ContainsFunc(h.MemberDepartments, func(d homeDepartment) bool { return d.ID == selected }) {
				return h, appErr(http.StatusBadRequest, "成员部门已变更，请刷新首页")
			}
			h.Department = selected
			return h, nil
		}
		// An unassigned account should see company recommendations, not
		// implicitly become the first duty (finance) in the list.
		if selected == "all" || (selected == "" && strings.TrimSpace(v.user.Department) == "") {
			h.Department = ""
			return h, nil
		}
		if selected == "" {
			for _, d := range h.MemberDepartments {
				if d.Name == strings.TrimSpace(v.user.Department) {
					h.Department = d.ID
					return h, nil
				}
			}
		}
	}
	if len(h.Departments) > 0 {
		pick := -1
		for i, dept := range h.Departments {
			if selected != "" && dept.ID == selected {
				pick = i
				break
			}
			if selected == "" && strings.Contains(v.user.Department, dept.Name) {
				pick = i
			}
		}
		if pick < 0 && selected != "" {
			return h, appErr(http.StatusBadRequest, "部门已变更，请刷新首页")
		}
		if pick < 0 {
			if h.Mode != "feishu" {
				h.Department = ""
				return h, nil
			}
			pick = 0
		}
		h.Department = h.Departments[pick].ID
	} else if selected != "" {
		return h, appErr(http.StatusBadRequest, "请先同步组织")
	}
	return h, nil
}

func (h homeView) departmentName() string {
	for _, d := range h.MemberDepartments {
		if d.ID == h.Department {
			return d.Name
		}
	}
	for _, d := range h.Departments {
		if d.ID == h.Department {
			return d.Name
		}
	}
	return h.Department
}

func (s *Server) handleDshHome(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	h, err := s.homeContext(ctx, v, r.URL.Query().Get("department"))
	if err != nil {
		s.writeAppErr(w, r, err)
		return
	}
	c, err := s.homeCatalog(ctx, v)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	h.Org = c.org
	h.Cards, h.Suggestions, h.Relay = homeRank(c.cards, h.departmentName(), h.Diagnosis)
	if h.Department != "" && len(h.Departments) > 0 && len(h.Cards) > 0 && !slices.ContainsFunc(h.Cards, func(c homeCard) bool { return c.dutyMatch }) {
		h.DutyFallback = true
		h.Relay = ""
	}
	var bases []int64
	for _, b := range c.bases {
		if v.kbMaintains(b) {
			bases = append(bases, b.ID)
		}
	}
	if len(bases) > 0 {
		groups, err := s.kbGaps(ctx, bases)
		if err != nil {
			s.internalErr(w, r, err)
			return
		}
		n := 0
		for _, id := range bases {
			n += len(groups[id])
		}
		h.Gaps = &n
		if len(bases) == 1 {
			h.KnowledgeID = bases[0]
		}
	}
	if c.crmManager(v) {
		count, err := s.store.HomeUnread(ctx, c.crm.ID)
		if err != nil {
			s.internalErr(w, r, err)
			return
		}
		h.CRM = &homeCRM{Name: c.crm.Slug, Title: c.crm.Title, Unread: count}
	}
	writeJSON(w, http.StatusOK, h)
}

type homeProfileChange struct {
	Version    *int   `json:"version"`
	Department string `json:"department"`
	Staffed    bool   `json:"staffed"`
	Answers    []int  `json:"answers"`
}

func changeHomeProfile(prev store.HomeProfile, req homeProfileChange, external bool) (store.HomeProfile, error) {
	if req.Version == nil || *req.Version != prev.Version {
		return prev, store.ErrConflict
	}
	if req.Department != "" {
		if external || !slices.Contains(homeDepartments[3:], req.Department) || len(req.Answers) != 0 || slices.Contains(prev.Departments, req.Department) || req.Staffed && req.Department != homeQuality {
			return prev, errors.New("当前不能添加此部门")
		}
		prev.Departments = append(prev.Departments, req.Department)
		if req.Staffed {
			prev.Answers[7] = 3
		}
	} else {
		if len(req.Answers) != 15 || req.Staffed {
			return prev, errors.New("请提交完整的 15 项诊断")
		}
		for i, a := range req.Answers {
			if a < 0 || a > 3 {
				return prev, errors.New("答案只能为未确认或 1 到 3 分")
			}
			prev.Answers[i] = a
		}
	}
	prev.Version++
	return prev, nil
}

func (s *Server) handleDshHomeProfile(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	if !v.access.Has(rbac.SettingsManage) {
		writeErr(w, 403, "需要设置管理权限并开启管理模式")
		return
	}
	var req homeProfileChange
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	p, err := s.store.HomeProfile(ctx)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	_, directory, err := s.homeFeishuDirectory(ctx)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	next, err := changeHomeProfile(p, req, len(directory) > 0)
	if err != nil && !errors.Is(err, store.ErrConflict) {
		writeErr(w, 400, err.Error())
		return
	}
	if err == nil {
		err = s.store.SaveHomeProfile(ctx, next, v.user.ID)
	}
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "诊断已更新，请刷新后再操作")
		return
	}
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	s.auditSystem(ctx, "dsh.home.profile", v.user.Username, map[string]any{"version": next.Version, "department": req.Department})
	writeJSON(w, 200, homeScore(next))
}

func (s *Server) handleDshHomeSync(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	if !v.access.Has(rbac.SettingsManage) {
		writeErr(w, 403, "无权同步飞书组织")
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeErr(w, 400, "需要确认完整同步")
		return
	}
	if _, err := s.feishuConfig(r.Context()); err != nil {
		writeErr(w, 409, "尚未配置飞书通讯录")
		return
	}
	res, err := s.syncFeishu(r.Context())
	// syncFeishu records upstream and empty-directory failures in the
	// result. Its Go error only indicates failure to store that record.
	if err != nil || res == nil || !res.OK {
		writeErr(w, 502, "飞书同步失败，请到管理后台查看同步记录")
		return
	}
	s.auditSystem(r.Context(), auditFeishuSync, v.user.Username, map[string]any{"manual": true, "source": "home", "remote": res.Remote})
	writeJSON(w, 200, map[string]int{"users": res.Remote})
}

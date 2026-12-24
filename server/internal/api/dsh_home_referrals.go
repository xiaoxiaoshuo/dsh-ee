package api

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/hikariming/dsh-ee/server/internal/store"
)

var homeRequestID = regexp.MustCompile("^[a-zA-Z0-9_-]{16,64}$")

func (s *Server) handleDshHomeRefer(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	var req struct {
		Confirm   bool   `json:"confirm"`
		Question  string `json:"question"`
		RequestID string `json:"request_id"`
		BaseID    int64  `json:"base_id"`
		CRMID     int64  `json:"crm_id"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Question = strings.TrimSpace(req.Question)
	if !req.Confirm || !homeRequestID.MatchString(req.RequestID) || !validHomeQuestion(req.Question) || req.BaseID < 0 || req.CRMID < 0 || req.BaseID == 0 && req.CRMID == 0 {
		writeErr(w, 400, "请确认问题内容及接收范围")
		return
	}
	ctx := r.Context()
	c, err := s.homeCatalog(ctx, v)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	if req.CRMID != 0 && (c.crm == nil || req.CRMID != c.crm.ID) || req.BaseID != 0 && !slices.ContainsFunc(c.bases, func(b *store.KBase) bool { return b.ID == req.BaseID }) {
		writeErr(w, 403, "无权向该目标提交")
		return
	}
	result, err := s.routeHomeQuestion(ctx, v, c, req.Question)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	if result.Decision != "uncovered" {
		writeErr(w, 409, "已有可用办理方式，请重新匹配")
		return
	}
	id, err := s.store.CreateHomeReferral(ctx, store.HomeReferral{RequestID: req.RequestID, UserID: v.user.ID, Question: req.Question, CRMAssetID: req.CRMID, BaseID: req.BaseID})
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, 409, "本次提交内容已变更，请重新匹配")
		return
	}
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) handleDshHomeInbox(w http.ResponseWriter, r *http.Request) {
	v, ok := s.homeViewer(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	c, err := s.homeCatalog(ctx, v)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	if !c.crmManager(v) {
		writeErr(w, 403, "无权处理 CRM 待核线索")
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			ID int64 `json:"id"`
		}
		if !readJSON(w, r, &req) {
			return
		}
		err = s.store.ReadHomeReferral(ctx, c.crm.ID, req.ID)
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, 404, "线索不存在或已处理")
			return
		}
		if err != nil {
			s.internalErr(w, r, err)
			return
		}
	}
	items, err := s.store.HomeInbox(ctx, c.crm.ID)
	if err != nil {
		s.internalErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

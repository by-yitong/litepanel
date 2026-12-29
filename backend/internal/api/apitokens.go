package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

// API Token 管理(authed 组;仅本人,admin 也只管自己的)。
// 明文 token 仅在创建响应中出现一次,列表只给 prefix。

type apiTokenCreateRequest struct {
	Name            string `json:"name"`
	Scope           string `json:"scope"` // read|write,空缺省 read
	RequireApproval bool   `json:"requireApproval"`
	ExpiresInDays   *int   `json:"expiresInDays"` // 省略=永不过期
}

// apiTokenCreatedView 创建响应:token 记录 + 明文(仅此一次)。
type apiTokenCreatedView struct {
	model.ApiToken
	Token string `json:"token"`
}

func (s *Server) listApiTokens(c *gin.Context) {
	items, err := s.Panel.ApiTokens.List(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"items": items})
}

func (s *Server) createApiToken(c *gin.Context) {
	var req apiTokenCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	tok, plain, err := s.Panel.ApiTokens.Create(viewerFrom(c), req.Name, req.Scope, req.RequireApproval, req.ExpiresInDays)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "api_token.create", "api_token", &tok.ID, tok.Name, "scope="+tok.Scope)
	created(c, apiTokenCreatedView{ApiToken: *tok, Token: plain})
}

func (s *Server) deleteApiToken(c *gin.Context) {
	id, okID := paramID(c)
	if !okID {
		return
	}
	if err := s.Panel.ApiTokens.Revoke(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "api_token.revoke", "api_token", &id, "", "")
	ok(c, gin.H{"ok": true, "id": id})
}

// ---- 写审批 ----

func (s *Server) listApprovals(c *gin.Context) {
	items, err := s.Panel.ApiTokens.ListApprovals(viewerFrom(c), c.Query("status"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"items": items, "total": len(items)})
}

// requireWebDecision 审批决定只能由网页/App 登录态作出:
// 持 token 的调用方(被审批对象)不得批准/拒绝自己的待批请求。
func requireWebDecision(c *gin.Context) bool {
	if viewerFrom(c).Source != model.SourceWeb {
		failHint(c, http.StatusForbidden, "审批决定只能在面板网页端作出",
			"请登录面板网页端在审批列表中批准或拒绝;API Token 不能批准自己的写请求")
		return false
	}
	return true
}

func (s *Server) approveApproval(c *gin.Context) {
	if !requireWebDecision(c) {
		return
	}
	id, okID := paramID(c)
	if !okID {
		return
	}
	viewer := viewerFrom(c)
	approval, err := s.Panel.ApiTokens.GetApproval(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if approval.Status != model.ApprovalStatusPending {
		failHint(c, http.StatusConflict, "该审批已处理,当前状态: "+approval.Status,
			"GET /api/v1/approvals 查看最新状态;已执行的请求结果在 resultStatus/resultBody")
		return
	}
	// 重放前校验原 token 仍有效(未吊销/未过期)且所属用户未禁用。
	tok, err := s.Panel.ApiTokens.TokenByID(approval.TokenID)
	if err != nil || (tok.ExpiresAt != nil && time.Now().After(*tok.ExpiresAt)) {
		failHint(c, http.StatusConflict, "原 API Token 已吊销或过期,无法执行",
			"请拒绝该审批,并让调用方用有效 token 重新发起请求")
		return
	}
	var owner model.User
	if err := s.Panel.DB.First(&owner, approval.UserID).Error; err != nil || owner.Status == model.UserStatusDisabled {
		failHint(c, http.StatusConflict, "请求所属账号不存在或已被禁用,无法执行",
			"请拒绝该审批,或先恢复账号状态")
		return
	}
	decided, err := s.Panel.ApiTokens.DecideApproval(id, model.ApprovalStatusApproved)
	if err != nil {
		respondErr(c, err)
		return
	}
	if !decided {
		failHint(c, http.StatusConflict, "该审批已被处理", "GET /api/v1/approvals 查看最新状态")
		return
	}

	// 内部重放:不带 token 明文(不存库),改带进程内密钥 + 审批标记头,
	// 中间件校验密钥与 approved 状态/method/path 后以原 token 身份放行。
	target := approval.Path
	if approval.Query != "" {
		target += "?" + approval.Query
	}
	req := httptest.NewRequest(approval.Method, target, strings.NewReader(approval.Body))
	if approval.ContentType != "" {
		req.Header.Set("Content-Type", approval.ContentType)
	}
	req.Header.Set(headerInternalKey, s.internalKey)
	req.Header.Set(headerApprovedID, strconv.FormatUint(uint64(id), 10))
	req.Header.Set(headerSource, approval.Source)
	rec := httptest.NewRecorder()
	s.router.ServeHTTP(rec, req)

	_ = s.Panel.ApiTokens.CompleteApproval(id, rec.Code, rec.Body.String())
	s.audit(c, "approval.approve", "approval", &id, approval.TokenName,
		approval.Method+" "+approval.Path+" -> "+strconv.Itoa(rec.Code))
	updated, err := s.Panel.ApiTokens.GetApproval(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, updated)
}

func (s *Server) rejectApproval(c *gin.Context) {
	if !requireWebDecision(c) {
		return
	}
	id, okID := paramID(c)
	if !okID {
		return
	}
	viewer := viewerFrom(c)
	approval, err := s.Panel.ApiTokens.GetApproval(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if approval.Status != model.ApprovalStatusPending {
		failHint(c, http.StatusConflict, "该审批已处理,当前状态: "+approval.Status,
			"GET /api/v1/approvals 查看最新状态")
		return
	}
	decided, err := s.Panel.ApiTokens.DecideApproval(id, model.ApprovalStatusRejected)
	if err != nil {
		respondErr(c, err)
		return
	}
	if !decided {
		failHint(c, http.StatusConflict, "该审批已被处理", "GET /api/v1/approvals 查看最新状态")
		return
	}
	s.audit(c, "approval.reject", "approval", &id, approval.TokenName, approval.Method+" "+approval.Path)
	updated, err := s.Panel.ApiTokens.GetApproval(viewer, id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, updated)
}

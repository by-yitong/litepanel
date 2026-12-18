// Shares 资源共享 API(v0.7):站点/容器共享给指定用户或所有人。
// 路由挂 authed 组;管理端点(GET/POST/DELETE /shares)仅资源归属人或 admin 可用,
// GET /shares/mine 为被共享者视角。契约见 docs/api/shares.md。
package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

type shareHandlers struct {
	panel *service.Panel
}

// 请求 DTO。
type shareCreateRequest struct {
	ResourceType   string   `json:"resourceType"`   // site | container
	ResourceKey    string   `json:"resourceKey"`    // site: 站点 ID;container: 容器短 ID
	TargetType     string   `json:"targetType"`     // user | all
	TargetUsername string   `json:"targetUsername"` // targetType=user 时必填
	Perms          []string `json:"perms"`          // view/manage/delete 至少含一个合法值(空 → 400 perms 不能为空)
}

// shareMineItem GET /shares/mine 响应元素(挂载字段仅 static 站点且目录有效时返回)。
type shareMineItem struct {
	ID            uint      `json:"id"`
	ResourceType  string    `json:"resourceType"`
	ResourceKey   string    `json:"resourceKey"`
	ResourceName  string    `json:"resourceName"`
	OwnerUsername string    `json:"ownerUsername"`
	Perms         []string  `json:"perms"`
	MountPrefix   string    `json:"mountPrefix,omitempty"`
	Writable      *bool     `json:"writable,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// RegisterShareRoutes 在已认证组 g 上注册共享路由。
func RegisterShareRoutes(g *gin.RouterGroup, panel *service.Panel) {
	h := &shareHandlers{panel: panel}
	sg := g.Group("/shares")
	sg.GET("", h.listGrants)
	sg.POST("", h.createGrant)
	sg.GET("/mine", h.myShares)
	sg.DELETE("/:id", h.deleteGrant)
}

// shareResource 校验资源共享端点的资源参数并返回资源展示名:
// resourceType 非法或 resourceKey 缺失 → 400 资源类型不合法/参数错误;
// 资源不存在或当前 viewer 非归属人(且非 admin)→ 404 资源不存在或无权访问。
// 返回 (resourceKey, 展示名, 归属用户名或用户 ID, ok)。
func (h *shareHandlers) shareResource(c *gin.Context, viewer *service.Viewer, rtype, key string) (name string, ownerUsername string, ownerUserID uint, ok bool) {
	switch rtype {
	case model.ShareResSite:
		siteID, err := strconv.ParseUint(key, 10, 64)
		if err != nil {
			fail(c, http.StatusBadRequest, "参数错误")
			return "", "", 0, false
		}
		var site model.Site
		if err := h.panel.DB.First(&site, uint(siteID)).Error; err != nil {
			fail(c, http.StatusNotFound, "资源不存在或无权访问")
			return "", "", 0, false
		}
		if !viewer.IsAdmin && site.UserID != viewer.ID {
			fail(c, http.StatusNotFound, "资源不存在或无权访问")
			return "", "", 0, false
		}
		return siteTargetName(&site), "", site.UserID, true
	case model.ShareResContainer:
		items, err := h.panel.Docker.ListContainers()
		if err != nil {
			respondErr(c, err)
			return "", "", 0, false
		}
		for _, it := range items {
			if it.ID != key {
				continue
			}
			if !viewer.IsAdmin && it.Owner != viewer.Username {
				fail(c, http.StatusNotFound, "资源不存在或无权访问")
				return "", "", 0, false
			}
			return key, it.Owner, 0, true
		}
		fail(c, http.StatusNotFound, "资源不存在或无权访问")
		return "", "", 0, false
	default:
		fail(c, http.StatusBadRequest, "资源类型不合法")
		return "", "", 0, false
	}
}

// shareGrantTargetName 审计目标名:site:<主域名> / container:<短ID> → <目标>(<权限>)。
func shareGrantTargetName(rtype, resourceName, targetLabel, perms string) string {
	return rtype + ":" + resourceName + " → " + targetLabel + "(" + perms + ")"
}

// shareTargetLabel 授权目标的人读标签:all → 所有用户,否则目标用户名。
func shareTargetLabel(targetType, targetUsername string) string {
	if targetType == model.ShareTypeAll {
		return "所有用户"
	}
	return targetUsername
}

// grantTargetName 按授权记录拼审计目标名(站点已删时资源名回退为 key)。
func (h *shareHandlers) grantTargetName(grant *model.ShareGrant) string {
	resourceName := grant.ResourceKey
	targetLabel := shareTargetLabel(grant.TargetType, "")
	if grant.TargetType == model.ShareTypeUser {
		var target model.User
		if err := h.panel.DB.First(&target, grant.TargetUserID).Error; err == nil {
			targetLabel = shareTargetLabel(grant.TargetType, target.Username)
		}
	}
	if grant.ResourceType == model.ShareResSite {
		if siteID, err := strconv.ParseUint(grant.ResourceKey, 10, 64); err == nil {
			var site model.Site
			if err := h.panel.DB.First(&site, uint(siteID)).Error; err == nil {
				resourceName = siteTargetName(&site)
			}
		}
	}
	return shareGrantTargetName(grant.ResourceType, resourceName, targetLabel, grant.Perms)
}

// listGrants GET /shares?resourceType=&resourceKey= 某资源的授权列表(管理视角)。
func (h *shareHandlers) listGrants(c *gin.Context) {
	rtype, key := c.Query("resourceType"), c.Query("resourceKey")
	if rtype == "" || key == "" {
		fail(c, http.StatusBadRequest, "资源类型不合法")
		return
	}
	if _, _, _, valid := h.shareResource(c, viewerFrom(c), rtype, key); !valid {
		return
	}
	grants, err := h.panel.Shares.ListGrants(rtype, key)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, grants)
}

// createGrant POST /shares 创建/更新授权(upsert)。
func (h *shareHandlers) createGrant(c *gin.Context) {
	viewer := viewerFrom(c)
	var req shareCreateRequest
	if !bindJSON(c, &req) {
		return
	}
	if req.ResourceType != model.ShareResSite && req.ResourceType != model.ShareResContainer {
		fail(c, http.StatusBadRequest, "资源类型不合法")
		return
	}
	resourceName, ownerUsername, ownerUserID, valid := h.shareResource(c, viewer, req.ResourceType, req.ResourceKey)
	if !valid {
		return
	}
	if req.TargetType != model.ShareTypeUser && req.TargetType != model.ShareTypeAll {
		fail(c, http.StatusBadRequest, "targetType 不合法")
		return
	}
	var targetUserID uint
	targetLabel := "所有用户"
	if req.TargetType == model.ShareTypeUser {
		if req.TargetUsername == "" {
			fail(c, http.StatusBadRequest, "必须指定目标用户")
			return
		}
		var target model.User
		if err := h.panel.DB.Where("username = ?", req.TargetUsername).First(&target).Error; err != nil {
			fail(c, http.StatusBadRequest, "用户不存在")
			return
		}
		if target.Status != model.UserStatusEnabled {
			fail(c, http.StatusBadRequest, "用户不存在")
			return
		}
		// 目标用户是资源归属人自己 → 拒绝(归属人天然全权限)
		isOwner := (req.ResourceType == model.ShareResSite && target.ID == ownerUserID) ||
			(req.ResourceType == model.ShareResContainer && target.Username == ownerUsername)
		if isOwner {
			fail(c, http.StatusBadRequest, "不能共享给自己")
			return
		}
		targetUserID = target.ID
		targetLabel = target.Username
	}
	perms, err := service.NormalizeSharePerms(req.Perms)
	if err != nil {
		respondErr(c, err)
		return
	}
	permStr := strings.Join(perms, ",")
	grant := &model.ShareGrant{
		TargetType:   req.TargetType,
		TargetUserID: targetUserID,
		ResourceType: req.ResourceType,
		ResourceKey:  req.ResourceKey,
		OwnerUserID:  viewer.ID,
		Perms:        permStr,
	}
	existing, err := h.panel.Shares.FindGrant(grant.TargetType, grant.TargetUserID, grant.ResourceType, grant.ResourceKey)
	if err != nil {
		respondErr(c, err)
		return
	}
	if err := h.panel.Shares.Upsert(grant); err != nil {
		respondErr(c, err)
		return
	}
	action := "share.grant"
	if existing != nil {
		action = "share.update"
	}
	targetName := shareGrantTargetName(req.ResourceType, resourceName, targetLabel, permStr)
	h.panel.Audit.Record(viewer, action, "share", nil, targetName, "")
	ok(c, gin.H{"id": grant.ID})
}

// deleteGrant DELETE /shares/:id 撤销授权(仅发起人或 admin)。
func (h *shareHandlers) deleteGrant(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	viewer := viewerFrom(c)
	var grant model.ShareGrant
	if err := h.panel.DB.First(&grant, id).Error; err != nil {
		fail(c, http.StatusNotFound, "共享不存在或无权访问")
		return
	}
	if !viewer.IsAdmin && grant.OwnerUserID != viewer.ID {
		fail(c, http.StatusNotFound, "共享不存在或无权访问")
		return
	}
	if err := h.panel.DB.Delete(&grant).Error; err != nil {
		respondErr(c, service.Errf(500, "删除共享授权失败: %v", err))
		return
	}
	h.panel.Audit.Record(viewer, "share.revoke", "share", nil, h.grantTargetName(&grant), "")
	ok(c, gin.H{"ok": true})
}

// myShares GET /shares/mine 当前用户收到的授权(被共享者视角)。
func (h *shareHandlers) myShares(c *gin.Context) {
	viewer := viewerFrom(c)
	var grants []model.ShareGrant
	if err := h.panel.DB.Where("target_type = ? OR target_user_id = ?", model.ShareTypeAll, viewer.ID).
		Order("id ASC").Find(&grants).Error; err != nil {
		respondErr(c, service.Errf(500, "查询共享授权失败: %v", err))
		return
	}
	ownerIDs := make([]uint, 0, len(grants))
	for i := range grants {
		ownerIDs = append(ownerIDs, grants[i].OwnerUserID)
	}
	names := h.panel.Shares.OwnerNames(ownerIDs)

	// 站点名批量加载;容器名经 docker 列表解析(列表失败回退 resourceKey)
	siteByID := map[uint]*model.Site{}
	for i := range grants {
		if grants[i].ResourceType != model.ShareResSite {
			continue
		}
		if siteID, err := strconv.ParseUint(grants[i].ResourceKey, 10, 64); err == nil {
			if _, seen := siteByID[uint(siteID)]; !seen {
				siteByID[uint(siteID)] = nil
			}
		}
	}
	if len(siteByID) > 0 {
		ids := make([]uint, 0, len(siteByID))
		for id := range siteByID {
			ids = append(ids, id)
		}
		var sites []model.Site
		if err := h.panel.DB.Where("id IN ?", ids).Find(&sites).Error; err == nil {
			for i := range sites {
				siteByID[sites[i].ID] = &sites[i]
			}
		}
	}
	containerNames := map[string]string{}
	if containers, err := h.panel.Docker.ListContainers(); err == nil {
		for _, it := range containers {
			containerNames[it.ID] = it.Name
		}
	}

	items := make([]shareMineItem, 0, len(grants))
	for i := range grants {
		grant := &grants[i]
		item := shareMineItem{
			ID:            grant.ID,
			ResourceType:  grant.ResourceType,
			ResourceKey:   grant.ResourceKey,
			ResourceName:  "",
			OwnerUsername: names[grant.OwnerUserID],
			Perms:         strings.Split(grant.Perms, ","),
			CreatedAt:     grant.CreatedAt,
		}
		switch grant.ResourceType {
		case model.ShareResSite:
			var site *model.Site
			if siteID, err := strconv.ParseUint(grant.ResourceKey, 10, 64); err == nil {
				site = siteByID[uint(siteID)]
			}
			if site == nil || site.UserID == viewer.ID {
				continue // 站点已删或本就归属自己 → 不回显
			}
			item.ResourceName = siteTargetName(site)
			// 可挂载站点(wwwroot 内的 static 根目录)→ 返回文件管理器挂载信息
			if prefix, mountable := h.panel.Websites.ShareMountPrefixFor(site, item.OwnerUsername); mountable {
				writable := strings.Contains(grant.Perms, model.SharePermManage)
				// 与终端/文件管理器家目录视角一致:/home/<用户名>/@shared/...
				item.MountPrefix = "/home/" + viewer.Username + prefix
				item.Writable = &writable
			}
		case model.ShareResContainer:
			if grant.OwnerUserID == viewer.ID {
				continue // 自己发起的共享不回显
			}
			item.ResourceName = grant.ResourceKey
			if name, hit := containerNames[grant.ResourceKey]; hit {
				item.ResourceName = name
			}
		}
		items = append(items, item)
	}
	ok(c, items)
}

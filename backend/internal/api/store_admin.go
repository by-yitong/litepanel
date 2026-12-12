// 软件商店目录动态化管理路由(全部 admin-only;契约见 docs/api/store.md「目录动态化与管理」)。
// 响应形态与用户侧详情一致(StoreAppDef:id=appKey、versions 为「版本号 → 模板」map)。
package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// storeAdminVersionRequest admin 请求中的单版本定义(结构同用户侧详情的版本模板)。
type storeAdminVersionRequest struct {
	Version string                `json:"version"`
	Image   string                `json:"image"`
	Ports   []model.PortMapping   `json:"ports"`
	Env     []model.StoreEnvDef   `json:"env"`
	Volumes []model.VolumeMapping `json:"volumes"`
	Command string                `json:"command"`
}

// storeAdminAppRequest 创建/更新目录条目请求(创建必带 appKey;更新以路径 :appKey 为准,body 中 appKey 忽略)。
type storeAdminAppRequest struct {
	AppKey      string                     `json:"appKey"`
	Name        string                     `json:"name"`
	Category    string                     `json:"category"`
	Description string                     `json:"description"`
	Logo        string                     `json:"logo"`
	Website     string                     `json:"website"`
	Github      string                     `json:"github"`
	Document    string                     `json:"document"`
	MinConfig   string                     `json:"minConfig"`
	Readme      string                     `json:"readme"`
	Versions    []storeAdminVersionRequest `json:"versions"`
}

// storeAdminPayload 请求 → service 载荷。
func storeAdminPayload(req storeAdminAppRequest) service.StoreAppPayload {
	versions := make([]service.StoreAppVersionPayload, 0, len(req.Versions))
	for i := range req.Versions {
		v := &req.Versions[i]
		versions = append(versions, service.StoreAppVersionPayload{
			Version: v.Version,
			Image:   v.Image,
			Ports:   v.Ports,
			Env:     v.Env,
			Volumes: v.Volumes,
			Command: v.Command,
		})
	}
	return service.StoreAppPayload{
		Name:        req.Name,
		Category:    req.Category,
		Description: req.Description,
		Logo:        req.Logo,
		Website:     req.Website,
		Github:      req.Github,
		Document:    req.Document,
		MinConfig:   req.MinConfig,
		Readme:      req.Readme,
		Versions:    versions,
	}
}

// RegisterStoreAdminRoutes 注册软件商店目录管理路由(挂 admin 组,路径前缀 /admin/store)。
func RegisterStoreAdminRoutes(admin *gin.RouterGroup, svc *service.StoreService, audit *service.AuditService) {
	h := &storeHandler{svc: svc, audit: audit}
	admin.GET("/admin/store/apps", h.adminListApps)
	admin.POST("/admin/store/apps", h.adminCreateApp)
	admin.PUT("/admin/store/apps/:appKey", h.adminUpdateApp)
	admin.DELETE("/admin/store/apps/:appKey", h.adminDeleteApp)
}

func (h *storeHandler) adminListApps(c *gin.Context) {
	defs, err := h.svc.AdminList()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, defs)
}

func (h *storeHandler) adminCreateApp(c *gin.Context) {
	var req storeAdminAppRequest
	if !bindJSON(c, &req) {
		return
	}
	def, err := h.svc.AdminCreate(req.AppKey, storeAdminPayload(req))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.app.create", "store", nil, req.AppKey, def.Name)
	created(c, def)
}

func (h *storeHandler) adminUpdateApp(c *gin.Context) {
	var req storeAdminAppRequest
	if !bindJSON(c, &req) {
		return
	}
	// 更新以路径参数为准,忽略 body 中的 appKey(契约:body 不含 appKey)
	appKey := c.Param("appKey")
	def, err := h.svc.AdminUpdate(appKey, storeAdminPayload(req))
	if err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.app.update", "store", nil, appKey, def.Name)
	ok(c, def)
}

func (h *storeHandler) adminDeleteApp(c *gin.Context) {
	appKey := c.Param("appKey")
	if err := h.svc.AdminDelete(appKey); err != nil {
		respondErr(c, err)
		return
	}
	h.audit.Record(viewerFrom(c), "store.app.delete", "store", nil, appKey, "")
	ok(c, gin.H{"ok": true})
}

// storeAssetExts GET /store/assets/:file 后缀白名单(ext → Content-Type)。
var storeAssetExts = map[string]string{
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".jpg":  "image/jpeg",
	".webp": "image/webp",
}

// storeAssetResolve 解析资源文件名:拒绝路径分隔符,filepath.Clean 后须与原名一致
// (排除 ".."、"." 及嵌入路径元素),再校验后缀白名单;返回(绝对路径, Content-Type, 是否放行)。
func storeAssetResolve(dataDir, name string) (string, string, bool) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return "", "", false
	}
	cleaned := filepath.Clean(name)
	if cleaned != name || cleaned == "." || cleaned == ".." {
		return "", "", false
	}
	ctype, allowed := storeAssetExts[strings.ToLower(filepath.Ext(cleaned))]
	if !allowed {
		return "", "", false
	}
	return filepath.Join(dataDir, "store", "assets", cleaned), ctype, true
}

// getStoreAsset GET /api/v1/store/assets/:file(公开,logo 供 <img> 直接引用):
// 仅 .png/.svg/.jpg/.webp;根目录 <DataDir>/store/assets/;目录或文件不存在、
// 穿越形文件名一律 404(envelope)。成功返回文件字节本身。
func (s *Server) getStoreAsset(c *gin.Context) {
	full, ctype, allowed := storeAssetResolve(s.Panel.Cfg.DataDir, c.Param("file"))
	if !allowed {
		fail(c, http.StatusNotFound, "资源不存在")
		return
	}
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		fail(c, http.StatusNotFound, "资源不存在")
		return
	}
	c.Header("Content-Type", ctype)
	c.File(full)
}

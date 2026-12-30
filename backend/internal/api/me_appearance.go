package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

// 按用户外观偏好(契约见 docs/api/me-appearance.md):模式/主题色/背景图/卡片透明度/毛玻璃模糊。
// 与菜单偏好同模式:users.appearance JSON 列,NULL=全默认;背景图字节存 <DataDir>/backgrounds/<uid>.jpg。

const backgroundMaxBytes = 8 << 20 // 背景图解码后大小上限 8MB

// backgroundFilenameRe GET /backgrounds/:file 白名单:固定命名 <uid>.jpg(纯数字)。
var backgroundFilenameRe = regexp.MustCompile(`^[0-9]+\.jpg$`)

// allowedBackgroundMime 背景图上传允许的 MIME 白名单(与头像同三种)。
var allowedBackgroundMime = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
}

// loadUserAppearance 按 viewer 查外观偏好并规范化;未设置/查库失败返回全默认。
func (s *Server) loadUserAppearance(viewerID uint) *model.AppearancePrefs {
	var user model.User
	if err := s.Panel.DB.First(&user, viewerID).Error; err == nil {
		return user.Appearance.Normalize()
	}
	return model.DefaultAppearance()
}

// saveUserAppearance 把规范化后的外观写回 users.appearance。
func (s *Server) saveUserAppearance(viewerID uint, prefs *model.AppearancePrefs) error {
	var user model.User
	if err := s.Panel.DB.First(&user, viewerID).Error; err != nil {
		return err
	}
	user.Appearance = prefs.Normalize()
	return s.Panel.DB.Save(&user).Error
}

// GET /api/v1/me/appearance(登录即可;未设置时返回全默认对象,非 null)。
func (s *Server) getMeAppearance(c *gin.Context) {
	ok(c, s.loadUserAppearance(viewerFrom(c).ID))
}

// updateAppearanceRequest PUT /me/appearance 请求体:字段全可选(指针区分未提供与显式空值,
// 如 bgImage:"" 为清除背景),在现值(或默认)上合并后整体校验。
type updateAppearanceRequest struct {
	Mode        *string `json:"mode"`
	Accent      *string `json:"accent"`
	BgImage     *string `json:"bgImage"`
	CardOpacity *int    `json:"cardOpacity"`
	Blur        *int    `json:"blur"`
}

// PUT /api/v1/me/appearance(登录即可;校验失败 400,成功返回合并后的完整外观)。
func (s *Server) putMeAppearance(c *gin.Context) {
	viewer := viewerFrom(c)
	var req updateAppearanceRequest
	if !bindJSON(c, &req) {
		return
	}
	prefs := s.loadUserAppearance(viewer.ID)
	if req.Mode != nil {
		switch *req.Mode {
		case model.AppearanceModeDark, model.AppearanceModeLight, model.AppearanceModeSystem:
			prefs.Mode = *req.Mode
		default:
			fail(c, http.StatusBadRequest, "外观模式须为 dark / light / system")
			return
		}
	}
	if req.Accent != nil {
		if !model.ValidAccentHex(*req.Accent) {
			fail(c, http.StatusBadRequest, "主题色须为 #rrggbb 格式")
			return
		}
		prefs.Accent = strings.ToLower(*req.Accent)
	}
	if req.BgImage != nil {
		if !model.ValidBgImage(*req.BgImage) {
			fail(c, http.StatusBadRequest, "背景图须为 http(s) 链接或上传后的站内路径")
			return
		}
		prefs.BgImage = *req.BgImage
	}
	if req.CardOpacity != nil {
		if *req.CardOpacity < 40 || *req.CardOpacity > 100 {
			fail(c, http.StatusBadRequest, "卡片透明度须在 40~100 之间")
			return
		}
		prefs.CardOpacity = *req.CardOpacity
	}
	if req.Blur != nil {
		if *req.Blur < 0 || *req.Blur > 24 {
			fail(c, http.StatusBadRequest, "毛玻璃模糊须在 0~24 之间")
			return
		}
		prefs.Blur = *req.Blur
	}
	if err := s.saveUserAppearance(viewer.ID, prefs); err != nil {
		fail(c, http.StatusInternalServerError, "保存外观失败: "+err.Error())
		return
	}
	uid := viewer.ID
	s.audit(c, "me.appearance", "user", &uid, viewer.Username, "")
	ok(c, prefs.Normalize())
}

// backgroundPath 上传背景的对外路径与落盘文件名(固定 <uid>.jpg,重复上传覆盖)。
func backgroundPath(uid uint) (string, string) {
	name := strconv.FormatUint(uint64(uid), 10) + ".jpg"
	return "/api/v1/backgrounds/" + name, filepath.Join("backgrounds", name)
}

type uploadMeBackgroundRequest struct {
	Data string `json:"data"` // 图片字节的 base64 编码
	Mime string `json:"mime"` // image/png | image/jpeg | image/webp
}

// POST /api/v1/me/background(登录即可):上传背景图(照头像的 base64 模式)。
// 校验顺序:mime 白名单 → base64 解码 → 非空 → ≤8MB → 魔数嗅探与声明 mime 一致;
// 成功写入 <DataDir>/backgrounds/<uid>.jpg 并把外观 bgImage 指向固定路径。
func (s *Server) uploadMeBackground(c *gin.Context) {
	// base64 后 ~11MB,超限直接断读,防恶意超大 body 全量进内存
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 12<<20)
	viewer := viewerFrom(c)
	var req uploadMeBackgroundRequest
	if !bindJSON(c, &req) {
		return
	}
	if !allowedBackgroundMime[req.Mime] {
		fail(c, http.StatusBadRequest, "不支持的背景图格式")
		return
	}
	raw, err := decodeAvatarBase64(req.Data)
	if err != nil {
		fail(c, http.StatusBadRequest, "背景图数据 base64 解码失败")
		return
	}
	if len(raw) == 0 {
		fail(c, http.StatusBadRequest, "背景图数据不能为空")
		return
	}
	if len(raw) > backgroundMaxBytes {
		fail(c, http.StatusBadRequest, "背景图文件需 ≤ 8MB")
		return
	}
	// 校验图片:按魔数嗅探实际类型,须与声明 mime 一致(防改扩展名/伪造类型落盘)
	if sniffed := http.DetectContentType(raw); sniffed != req.Mime {
		fail(c, http.StatusBadRequest, "背景图内容与声明格式不一致")
		return
	}
	path, rel := backgroundPath(viewer.ID)
	dir := filepath.Join(s.Panel.Cfg.DataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(c, http.StatusInternalServerError, "创建背景图目录失败: "+err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(s.Panel.Cfg.DataDir, rel), raw, 0o644); err != nil {
		fail(c, http.StatusInternalServerError, "写入背景图文件失败: "+err.Error())
		return
	}
	prefs := s.loadUserAppearance(viewer.ID)
	prefs.BgImage = path
	if err := s.saveUserAppearance(viewer.ID, prefs); err != nil {
		fail(c, http.StatusInternalServerError, "保存外观失败: "+err.Error())
		return
	}
	uid := viewer.ID
	s.audit(c, "me.background", "user", &uid, viewer.Username, "")
	ok(c, gin.H{"bgImage": path, "appearance": prefs.Normalize()})
}

// DELETE /api/v1/me/background(登录即可):清除背景——外观 bgImage 置空(外链/上传均清),
// 上传文件一并删除(不存在不报错);返回清除后的完整外观。
func (s *Server) deleteMeBackground(c *gin.Context) {
	viewer := viewerFrom(c)
	prefs := s.loadUserAppearance(viewer.ID)
	prefs.BgImage = ""
	if err := s.saveUserAppearance(viewer.ID, prefs); err != nil {
		fail(c, http.StatusInternalServerError, "保存外观失败: "+err.Error())
		return
	}
	_, rel := backgroundPath(viewer.ID)
	_ = os.Remove(filepath.Join(s.Panel.Cfg.DataDir, rel))
	uid := viewer.ID
	s.audit(c, "me.background.clear", "user", &uid, viewer.Username, "")
	ok(c, prefs.Normalize())
}

// GET /api/v1/backgrounds/:file(登录即可):读取上传背景图。
// 文件名仅允许 <纯数字>.jpg,其余(含穿越形)一律 404;Content-Type 按文件魔数嗅探
// (落盘名恒 .jpg,但实际可能是 png/webp 字节)。no-cache 让重复上传后能重新校验。
func (s *Server) getBackgroundFile(c *gin.Context) {
	name := c.Param("file")
	if !backgroundFilenameRe.MatchString(name) || filepath.Base(name) != name {
		fail(c, http.StatusNotFound, "背景图不存在")
		return
	}
	full := filepath.Join(s.Panel.Cfg.DataDir, "backgrounds", name)
	f, err := os.Open(full)
	if err != nil {
		fail(c, http.StatusNotFound, "背景图不存在")
		return
	}
	defer f.Close()
	head := make([]byte, 512)
	n, _ := f.Read(head)
	contentType := http.DetectContentType(head[:n])
	if !allowedBackgroundMime[contentType] {
		contentType = "image/jpeg"
	}
	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "private, no-cache")
	c.File(full)
}

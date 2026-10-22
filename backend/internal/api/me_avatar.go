package api

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
)

// 个人资料-自定义头像(契约见 docs/api/me-avatar.md):与预设头像键并存的三态之一。
// avatar 字段保存固定路径 /api/v1/avatars/<uid>.png;图片字节存 <DataDir>/avatars/<uid>.png。
// 服务端不做重采样/裁剪:客户端压缩好后以 base64 上传,解码字节原样落盘。

const avatarMaxBytes = 256 * 1024 // 解码后大小上限

// avatarFilenameRe GET /avatars/:file 白名单:固定命名 <uid>.png(纯数字)。
var avatarFilenameRe = regexp.MustCompile(`^[0-9]+\.png$`)

// allowedAvatarMime 上传允许的 MIME 白名单(仅三种,其余 400「不支持的头像格式」)。
var allowedAvatarMime = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/webp": true,
}

type uploadMeAvatarRequest struct {
	Data string `json:"data"` // 图片字节的 base64 编码
	Mime string `json:"mime"` // image/png | image/jpeg | image/webp
}

// decodeAvatarBase64 解析上传的 base64:容忍空白字符与无 padding 的标准字母表
// (前端 btoa 输出带 padding,部分库输出不带),两者都失败才判非法。
func decodeAvatarBase64(s string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', ' ', '\t':
			return -1
		}
		return r
	}, s)
	if raw, err := base64.StdEncoding.DecodeString(clean); err == nil {
		return raw, nil
	}
	return base64.RawStdEncoding.DecodeString(clean)
}

// avatarPath 自定义头像的对外路径与落盘文件名(固定 <uid>.png,重复上传覆盖)。
func avatarPath(uid uint) (string, string) {
	name := strconv.FormatUint(uint64(uid), 10) + ".png"
	return "/api/v1/avatars/" + name, filepath.Join("avatars", name)
}

// POST /api/v1/me/avatar(登录即可):上传自定义头像。
// 校验顺序:mime 白名单 → base64 解码 → 非空 → ≤256KB;成功写入文件并更新 users.avatar,
// 记审计 me.avatar(user, viewer.ID)。
func (s *Server) uploadMeAvatar(c *gin.Context) {
	// base64 后 ~350KB,超限直接断读,防恶意超大 body 全量进内存
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	viewer := viewerFrom(c)
	var req uploadMeAvatarRequest
	if !bindJSON(c, &req) {
		return
	}
	if !allowedAvatarMime[req.Mime] {
		fail(c, http.StatusBadRequest, "不支持的头像格式")
		return
	}
	raw, err := decodeAvatarBase64(req.Data)
	if err != nil {
		fail(c, http.StatusBadRequest, "头像数据 base64 解码失败")
		return
	}
	if len(raw) == 0 {
		fail(c, http.StatusBadRequest, "头像数据不能为空")
		return
	}
	if len(raw) > avatarMaxBytes {
		fail(c, http.StatusBadRequest, "头像文件需 ≤ 256KB")
		return
	}
	path, rel := avatarPath(viewer.ID)
	dir := filepath.Join(s.Panel.Cfg.DataDir, "avatars")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail(c, http.StatusInternalServerError, "创建头像目录失败: "+err.Error())
		return
	}
	// os.WriteFile 截断覆盖写,不产生临时/垃圾文件
	if err := os.WriteFile(filepath.Join(s.Panel.Cfg.DataDir, rel), raw, 0o644); err != nil {
		fail(c, http.StatusInternalServerError, "写入头像文件失败: "+err.Error())
		return
	}
	var user model.User
	if err := s.Panel.DB.First(&user, viewer.ID).Error; err != nil {
		respondErr(c, err)
		return
	}
	user.Avatar = path
	if err := s.Panel.DB.Save(&user).Error; err != nil {
		fail(c, http.StatusInternalServerError, "保存头像失败: "+err.Error())
		return
	}
	uid := viewer.ID
	s.audit(c, "me.avatar", "user", &uid, viewer.Username, "")
	ok(c, gin.H{"avatar": path})
}

// GET /api/v1/avatars/:file(登录即可):读取自定义头像,Content-Type image/png。
// 文件名仅允许 <纯数字>.png(上传时的固定命名),其余(含穿越形)一律 404;
// 文件不存在同样 404。错误走统一 envelope,成功返回文件字节本身。
func (s *Server) getAvatarFile(c *gin.Context) {
	name := c.Param("file")
	// 正则已排除 / 与 ..,filepath.Base 兜底防目录穿越(契约要求双重校验)
	if !avatarFilenameRe.MatchString(name) || filepath.Base(name) != name {
		fail(c, http.StatusNotFound, "头像不存在")
		return
	}
	full := filepath.Join(s.Panel.Cfg.DataDir, "avatars", name)
	if info, err := os.Stat(full); err != nil || info.IsDir() {
		fail(c, http.StatusNotFound, "头像不存在")
		return
	}
	c.Header("Content-Type", "image/png")
	c.File(full)
}

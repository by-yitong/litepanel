package api

// 文件管理器路由:契约见 docs/plan-six-features.md 第 1 节 / docs/api/files.md。
// v0.6:所有登录用户可用;普通用户路径经 FilesJail 锁定在 <wwwroot>/<username>/ 内,
// 请求路径按用户视角翻译、响应路径回译;admin 维持全盘绝对路径。
// 普通用户视角与终端 bubblewrap 一致:家目录 /home/<username>,共享在 ~/​@shared 下。

import (
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/service"
)

// filesHandlers 文件管理器 handler 集合(方法挂在类型上,不污染包级命名空间)。
type filesHandlers struct {
	svc     *service.FilesService
	trash   *service.TrashService // 回收站:permanent=false 的删除入站
	audit   *service.AuditService
	website *service.WebsiteService
}

// record 写操作成功后记录操作日志(v0.5;失败仅记日志)。targetName 记用户视角路径。
func (h *filesHandlers) record(c *gin.Context, action, targetName string) {
	h.audit.Record(viewerFrom(c), action, "file", nil, targetName, "")
}

// jail 当前请求的路径牢笼;admin 返回 (nil, true) 表示不限制。
func (h *filesHandlers) jail(c *gin.Context) (*service.FilesJail, bool) {
	return filesJailFor(c, h.website)
}

// filesJailFor 构建当前请求的路径牢笼;admin 返回 (nil, true) 表示不限制。失败时已写响应。
// v0.7:普通用户的牢笼额外挂载被共享给自己的静态站点目录(~/​@shared/<owner>/<目录名>)。
// 回收站恢复路由同样使用(文件恢复的原路径 jail 校验)。
func filesJailFor(c *gin.Context, website *service.WebsiteService) (*service.FilesJail, bool) {
	viewer := viewerFrom(c)
	if viewer.IsAdmin {
		return nil, true
	}
	jail, err := service.NewFilesJailHome(website.WWWRootBase(viewer), viewer.Username)
	if err != nil {
		respondErr(c, err)
		return nil, false
	}
	for _, m := range website.SharedSiteMounts(viewer) {
		jail.Mount(m.Prefix, m.Root, m.Writable)
	}
	return jail, true
}

// filesRequireWritable 写操作前的可写校验:任一路径落在只读挂载内 → 403 并返回 false;
// admin(jail 为 nil)或自身根目录内恒可写。
func filesRequireWritable(c *gin.Context, jail *service.FilesJail, paths ...string) bool {
	if jail == nil {
		return true
	}
	for _, p := range paths {
		if !jail.Writable(p) {
			fail(c, http.StatusForbidden, "该目录为只读共享")
			return false
		}
	}
	return true
}

// filesResolve 单个路径翻译(jail 为 nil 时原样返回);失败时已写响应。
func filesResolve(c *gin.Context, jail *service.FilesJail, p string) (string, bool) {
	if jail == nil {
		return p, true
	}
	full, err := jail.Resolve(p)
	if err != nil {
		respondErr(c, err)
		return "", false
	}
	return full, true
}

// filesResolveAll 批量路径翻译;失败时已写响应。
func filesResolveAll(c *gin.Context, jail *service.FilesJail, paths []string) ([]string, bool) {
	if jail == nil {
		return paths, true
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		full, ok := filesResolve(c, jail, p)
		if !ok {
			return nil, false
		}
		out[i] = full
	}
	return out, true
}

// filesRestore 响应路径回译(jail 为 nil 时原样返回)。
func filesRestore(jail *service.FilesJail, p string) string {
	if jail == nil {
		return p
	}
	return jail.Restore(p)
}

// 请求 DTO(包级符号以 files 前缀命名)。
type filesContentRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type filesPathRequest struct {
	Path string `json:"path"`
}

type filesRenameRequest struct {
	Path    string `json:"path"`
	NewPath string `json:"newPath"`
}

type filesTransferRequest struct {
	Src string `json:"src"`
	Dst string `json:"dst"`
}

type filesPathsRequest struct {
	Paths []string `json:"paths"`
}

// filesDeleteRequest 删除请求:permanent=true 跳过回收站直删(缺省 false 入回收站)。
type filesDeleteRequest struct {
	Paths     []string `json:"paths"`
	Permanent bool     `json:"permanent"`
}

type filesChmodRequest struct {
	Paths []string `json:"paths"`
	Mode  string   `json:"mode"`
}

type filesCompressRequest struct {
	Paths []string `json:"paths"`
	Dest  string   `json:"dest"`
}

type filesExtractRequest struct {
	Src  string `json:"src"`
	Dest string `json:"dest"`
}

// RegisterFilesRoutes 在已认证组 g 上注册文件管理器全部路由(v0.6 开放,写操作记审计)。
func RegisterFilesRoutes(g *gin.RouterGroup, svc *service.FilesService, trash *service.TrashService, audit *service.AuditService, website *service.WebsiteService) {
	h := &filesHandlers{svc: svc, trash: trash, audit: audit, website: website}
	fg := g.Group("/files")
	fg.GET("/list", h.filesList)
	fg.GET("/content", h.filesReadContent)
	fg.PUT("/content", h.filesSaveContent)
	fg.POST("/mkdir", h.filesMkdir)
	fg.POST("/create", h.filesCreate)
	fg.POST("/rename", h.filesRename)
	fg.POST("/copy", h.filesCopy)
	fg.POST("/move", h.filesMove)
	fg.POST("/delete", h.filesDelete)
	fg.POST("/chmod", h.filesChmod)
	fg.POST("/compress", h.filesCompress)
	fg.POST("/extract", h.filesExtract)
	fg.GET("/download", h.filesDownload)
	fg.POST("/upload", h.filesUpload)
	fg.GET("/search", h.filesSearch)
}

func (h *filesHandlers) filesList(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	reqPath := c.Query("path")
	// 虚拟目录 ~/​@shared 与 ~/​@shared/<owner>:与终端挂载层级一致,无对应实体目录
	if jail != nil {
		if names, virtual := jail.VirtualList(reqPath); virtual {
			entries := make([]service.FilesEntry, 0, len(names))
			for _, name := range names {
				entries = append(entries, service.FilesEntry{Name: name, IsDir: true, Mode: "drwxr-xr-x"})
			}
			ok(c, &service.FilesListResult{Path: jail.ViewRoot() + strings.TrimPrefix(strings.TrimSuffix(reqPath, "/"), jail.ViewRoot()), Entries: entries})
			return
		}
	}
	path, valid := filesResolve(c, jail, reqPath)
	if !valid {
		return
	}
	res, err := h.svc.List(path, c.Query("all") == "1")
	if err != nil {
		respondErr(c, err)
		return
	}
	// 家目录列表注入虚拟 @shared 入口(有共享挂载且实体目录不存在时),与终端 ls ~ 一致
	if jail != nil && jail.HasMounts() && jail.IsHomePath(reqPath) {
		has := false
		for _, e := range res.Entries {
			if e.Name == "@shared" {
				has = true
			}
		}
		if !has {
			res.Entries = append(res.Entries, service.FilesEntry{Name: "@shared", IsDir: true, Mode: "drwxr-xr-x"})
		}
	}
	res.Path = filesRestore(jail, res.Path)
	ok(c, res)
}

func (h *filesHandlers) filesReadContent(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	path, valid := filesResolve(c, jail, c.Query("path"))
	if !valid {
		return
	}
	res, err := h.svc.ReadContent(path)
	if err != nil {
		respondErr(c, err)
		return
	}
	res.Path = filesRestore(jail, res.Path)
	ok(c, res)
}

func (h *filesHandlers) filesSaveContent(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesContentRequest
	if !bindJSON(c, &req) {
		return
	}
	path, valid := filesResolve(c, jail, req.Path)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Path) {
		return
	}
	if err := h.svc.SaveContent(path, req.Content); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, path)
	h.record(c, "files.save", req.Path)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesMkdir(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesPathRequest
	if !bindJSON(c, &req) {
		return
	}
	path, valid := filesResolve(c, jail, req.Path)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Path) {
		return
	}
	if err := h.svc.Mkdir(path); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, path)
	h.record(c, "files.mkdir", req.Path)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesCreate(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesPathRequest
	if !bindJSON(c, &req) {
		return
	}
	path, valid := filesResolve(c, jail, req.Path)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Path) {
		return
	}
	if err := h.svc.Create(path); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, path)
	h.record(c, "files.create", req.Path)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesRename(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesRenameRequest
	if !bindJSON(c, &req) {
		return
	}
	path, valid := filesResolve(c, jail, req.Path)
	if !valid {
		return
	}
	newPath, valid := filesResolve(c, jail, req.NewPath)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Path, req.NewPath) {
		return
	}
	if err := h.svc.Rename(path, newPath); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, newPath)
	h.record(c, "files.rename", req.Path+" -> "+req.NewPath)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesCopy(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesTransferRequest
	if !bindJSON(c, &req) {
		return
	}
	src, valid := filesResolve(c, jail, req.Src)
	if !valid {
		return
	}
	dst, valid := filesResolve(c, jail, req.Dst)
	if !valid {
		return
	}
	// copy 的源只需可读,仅校验目标可写
	if !filesRequireWritable(c, jail, req.Dst) {
		return
	}
	if err := h.svc.Copy(src, dst); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, dst)
	h.record(c, "files.copy", req.Src+" -> "+req.Dst)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesMove(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesTransferRequest
	if !bindJSON(c, &req) {
		return
	}
	src, valid := filesResolve(c, jail, req.Src)
	if !valid {
		return
	}
	dst, valid := filesResolve(c, jail, req.Dst)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Src, req.Dst) {
		return
	}
	if err := h.svc.Move(src, dst); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, dst)
	h.record(c, "files.move", req.Src+" -> "+req.Dst)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesDelete(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesDeleteRequest
	if !bindJSON(c, &req) {
		return
	}
	paths, valid := filesResolveAll(c, jail, req.Paths)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Paths...) {
		return
	}
	if req.Permanent {
		// 永久删除:跳过回收站,维持直删
		if err := h.svc.Delete(paths); err != nil {
			respondErr(c, err)
			return
		}
		h.audit.Record(viewerFrom(c), "files.delete", "file", nil, strings.Join(req.Paths, ", "), "永久删除")
		ok(c, gin.H{"ok": true})
		return
	}
	// 默认入回收站:逐条移入,遇错立即返回(已入站条目不回滚)
	viewer := viewerFrom(c)
	for i := range paths {
		// req.Paths[i] 为删除时的用户视角路径(admin 即绝对路径),入站固化为 origPathView
		if err := h.trash.AddFile(viewer, paths[i], req.Paths[i]); err != nil {
			respondErr(c, err)
			return
		}
	}
	h.record(c, "files.delete", strings.Join(req.Paths, ", "))
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesChmod(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesChmodRequest
	if !bindJSON(c, &req) {
		return
	}
	paths, valid := filesResolveAll(c, jail, req.Paths)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, req.Paths...) {
		return
	}
	if err := h.svc.Chmod(paths, req.Mode); err != nil {
		respondErr(c, err)
		return
	}
	h.record(c, "files.chmod", strings.Join(req.Paths, ", ")+" ("+req.Mode+")")
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesCompress(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesCompressRequest
	if !bindJSON(c, &req) {
		return
	}
	paths, valid := filesResolveAll(c, jail, req.Paths)
	if !valid {
		return
	}
	dest, valid := filesResolve(c, jail, req.Dest)
	if !valid {
		return
	}
	// 待压缩路径只需可读,仅校验产出目标可写
	if !filesRequireWritable(c, jail, req.Dest) {
		return
	}
	if err := h.svc.Compress(paths, dest); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, dest)
	h.record(c, "files.compress", req.Dest)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesExtract(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	var req filesExtractRequest
	if !bindJSON(c, &req) {
		return
	}
	src, valid := filesResolve(c, jail, req.Src)
	if !valid {
		return
	}
	dest, valid := filesResolve(c, jail, req.Dest)
	if !valid {
		return
	}
	// 压缩包只需可读,仅校验解压目标可写
	if !filesRequireWritable(c, jail, req.Dest) {
		return
	}
	if err := h.svc.Extract(src, dest); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, dest)
	h.record(c, "files.extract", req.Src+" -> "+req.Dest)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesDownload(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	path, valid := filesResolve(c, jail, c.Query("path"))
	if !valid {
		return
	}
	clean, err := h.svc.Download(path)
	if err != nil {
		respondErr(c, err)
		return
	}
	c.FileAttachment(clean, filepath.Base(clean))
}

func (h *filesHandlers) filesUpload(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	dir := c.PostForm("dir")
	if dir == "" {
		fail(c, http.StatusBadRequest, "缺少 dir 参数(目标目录,须绝对路径)")
		return
	}
	fullDir, valid := filesResolve(c, jail, dir)
	if !valid {
		return
	}
	if !filesRequireWritable(c, jail, dir) {
		return
	}
	form, err := c.MultipartForm()
	if err != nil {
		fail(c, http.StatusBadRequest, "请求必须是 multipart/form-data: "+err.Error())
		return
	}
	var headers []*multipart.FileHeader
	headers = append(headers, form.File["file"]...)
	headers = append(headers, form.File["files[]"]...)
	if len(headers) == 0 {
		fail(c, http.StatusBadRequest, "缺少上传文件(multipart 字段 file 或 files[])")
		return
	}
	if err := h.svc.Upload(fullDir, headers); err != nil {
		respondErr(c, err)
		return
	}
	service.ChownOwnPaths(jail, viewerFrom(c).ID, fullDir)
	h.record(c, "files.upload", dir)
	ok(c, gin.H{"ok": true})
}

func (h *filesHandlers) filesSearch(c *gin.Context) {
	jail, ready := h.jail(c)
	if !ready {
		return
	}
	limit := 0
	if raw := c.Query("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			fail(c, http.StatusBadRequest, "非法的 limit 参数: "+raw)
			return
		}
		limit = v
	}
	root, valid := filesResolve(c, jail, c.Query("path"))
	if !valid {
		return
	}
	entries, err := h.svc.Search(root, c.Query("q"), limit)
	if err != nil {
		respondErr(c, err)
		return
	}
	for i := range entries {
		entries[i].Path = filesRestore(jail, entries[i].Path)
	}
	ok(c, gin.H{"entries": entries})
}

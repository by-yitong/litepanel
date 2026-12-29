package api

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"litepanel/internal/model"
	"litepanel/internal/service"
)

// ---------- Websites(Nginx)----------

func (s *Server) websiteStatus(c *gin.Context) {
	ok(c, gin.H{"nginx": s.Panel.Websites.Status()})
}

func (s *Server) websiteInstall(c *gin.Context) {
	task, err := s.Panel.Websites.Install(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "nginx.install", "component", nil, "nginx", "")
	ok(c, gin.H{"taskId": task.ID})
}

func (s *Server) websiteOperate(c *gin.Context) {
	var req websiteOperationRequest
	if !bindJSON(c, &req) {
		return
	}
	if err := s.Panel.Websites.Operate(req.Operation); err != nil {
		respondErr(c, err)
		return
	}
	if req.Operation == "start" || req.Operation == "stop" || req.Operation == "restart" {
		s.audit(c, "nginx."+req.Operation, "component", nil, "nginx", "")
	}
	ok(c, gin.H{"ok": true})
}

// uploadSiteCert 手动上传证书:multipart 文件(cert/key)或 JSON 粘贴(certPem/keyPem),
// 后端校验 PEM 与证书私钥匹配后落盘 0600,返回 certPath/keyPath 供建站/SSL 页引用。
func (s *Server) uploadSiteCert(c *gin.Context) {
	var certPEM, keyPEM []byte
	if strings.HasPrefix(c.ContentType(), "multipart/form-data") {
		readPart := func(name string) ([]byte, error) {
			fh, err := c.FormFile(name)
			if err != nil {
				return nil, err
			}
			f, err := fh.Open()
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, (1<<20)+1))
		}
		var err error
		if certPEM, err = readPart("cert"); err != nil {
			respondErr(c, service.Errf(400, "缺少证书文件(cert)"))
			return
		}
		if keyPEM, err = readPart("key"); err != nil {
			respondErr(c, service.Errf(400, "缺少私钥文件(key)"))
			return
		}
	} else {
		var req struct {
			CertPEM string `json:"certPem"`
			KeyPEM  string `json:"keyPem"`
		}
		if !bindJSON(c, &req) {
			return
		}
		certPEM, keyPEM = []byte(req.CertPEM), []byte(req.KeyPEM)
	}
	result, err := s.Panel.Websites.StoreUploadedCert(certPEM, keyPEM)
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "site.cert_upload", "site", nil, strings.Join(result.Domains, ","), "")
	ok(c, result)
}

// websiteLogs Nginx 全局错误日志(admin-only 路由):读主配置 error_log
// (<DataDir>/nginx/nginx.log)。kind 缺省/为 error 时读该文件,其他值 → 400
// (全局 access_log 为 off,无全局访问日志可读)。tail/follow 语义同其他日志接口。
func (s *Server) websiteLogs(c *gin.Context) {
	if kind := c.Query("kind"); kind != "" && kind != "error" {
		fail(c, http.StatusBadRequest, "kind 不合法:仅支持 error")
		return
	}
	path := s.Panel.Websites.LogPath()
	tail := queryTail(c)
	if queryFollow(c) {
		streamTextFile(c, path, tail)
		return
	}
	plainTextFile(c, path, tail)
}

func (s *Server) websiteConfig(c *gin.Context) {
	content, err := s.Panel.Websites.ReadConfig()
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, gin.H{"content": content})
}

// ---------- PHP-FPM(php 站点运行时,v0.16 多实例)----------

// phpFPMStatus data 为数组:每个已装(ready php 运行环境)minor 一个实例状态。
func (s *Server) phpFPMStatus(c *gin.Context) {
	ok(c, s.Panel.PHPFPM.StatusAll())
}

// phpFPMOperate 实例生命周期操作;version(minor)必填,缺失或非法 → 400。
func (s *Server) phpFPMOperate(c *gin.Context) {
	var req phpFPMOperateRequest
	if !bindJSON(c, &req) {
		return
	}
	if !service.ValidMinor(req.Version) {
		fail(c, http.StatusBadRequest, "PHP 版本不合法: "+req.Version)
		return
	}
	if err := s.Panel.PHPFPM.Operate(req.Version, req.Operation); err != nil {
		respondErr(c, err)
		return
	}
	if req.Operation == "start" || req.Operation == "stop" || req.Operation == "restart" {
		s.audit(c, "phpfpm."+req.Operation, "component", nil, req.Version, "")
	}
	ok(c, gin.H{"ok": true})
}

// phpFPMLogs php-fpm 日志:version(minor)必填;type=main|slow(缺省 main;其他值按 main 处理),
// main 读 dataDir/php-fpm/<version>/php-fpm.log,slow 读慢请求日志 slow.log。
func (s *Server) phpFPMLogs(c *gin.Context) {
	version := c.Query("version")
	if version == "" {
		fail(c, http.StatusBadRequest, "必须指定 version")
		return
	}
	if !service.ValidMinor(version) {
		fail(c, http.StatusBadRequest, "PHP 版本不合法: "+version)
		return
	}
	path := s.Panel.PHPFPM.LogPath(version)
	if c.Query("type") == "slow" {
		path = s.Panel.PHPFPM.SlowLogPath(version)
	}
	tail := queryTail(c)
	if queryFollow(c) {
		streamTextFile(c, path, tail)
		return
	}
	plainTextFile(c, path, tail)
}

// ---------- Sites(站点)----------

func (s *Server) listSites(c *gin.Context) {
	sites, err := s.Panel.Websites.ListSites(viewerFrom(c))
	if err != nil {
		respondErr(c, err)
		return
	}
	if sites == nil {
		sites = []model.Site{}
	}
	ok(c, sites)
}

// siteOptions 建站可选项:wwwrootBase=~/www(字段名兼容),homeDir=真实家目录。
func (s *Server) siteOptions(c *gin.Context) {
	viewer := viewerFrom(c)
	ok(c, gin.H{"wwwrootBase": s.Panel.Websites.WWWRootBase(viewer), "homeDir": s.Panel.Websites.HomeDir(viewer)})
}

func (s *Server) createSite(c *gin.Context) {
	var req createSiteRequest
	if !bindJSON(c, &req) {
		return
	}
	// v0.12:openPort 仅项目类型站点支持(其余类型无从放行端口)
	if req.OpenPort != nil && *req.OpenPort && !model.IsProjectSiteType(req.Type) {
		fail(c, http.StatusBadRequest, "仅项目类型站点支持放行端口")
		return
	}
	// Mode 由服务端按 Type 推导,不信任客户端传入。
	site := &model.Site{
		Domains:       req.Domains,
		Type:          req.Type,
		Remark:        req.Remark,
		UpstreamAppID: req.UpstreamAppID,
		HTTPSMode:     req.HTTPSMode,
		Enabled:       true,
	}
	if req.Upstream != nil {
		site.Upstream = *req.Upstream
	}
	if req.PHPVersion != nil {
		site.PHPVersion = *req.PHPVersion
	}
	if req.Root != nil {
		site.Root = *req.Root
	}
	if req.CertPath != nil {
		site.CertPath = *req.CertPath
	}
	if req.KeyPath != nil {
		site.KeyPath = *req.KeyPath
	}
	if req.Enabled != nil {
		site.Enabled = *req.Enabled
	}
	if req.ListenPort != nil {
		site.ListenPort = *req.ListenPort
	}
	if req.HttpsPort != nil {
		site.HttpsPort = *req.HttpsPort
	}
	// v0.10.1 binary 类型编排,v0.11 推广到项目类型 {node, go, python, java, binary}:
	// 先建本地进程应用(名=站点主域名,autoStart),成功后回填 UpstreamAppID 与 Upstream
	// (127.0.0.1:<port>)再走统一建站管线;应用创建失败(重名等)→ 400 原样返回(尚未建站点);
	// 建站失败 → 回滚卸载刚建的应用(失败仅记日志,不掩盖原错误)。
	// 启动策略:无 venv 且不装依赖 → 建站成功后同步启动(失败仅记日志);
	// 有 venv 或要装依赖 → 发起 project_init 异步任务,任务成功末尾再启动(响应带 taskId)。
	// binary 恒走编排(现状);其余项目类型仅在请求携带项目字段时编排,未携带保持旧行为
	// (手动 upstream 反代,不建应用),存量 node/go/python/java 建站请求不受影响。
	var linkedApp *model.App
	var initTask *model.Task
	if model.IsProjectSiteType(req.Type) && len(req.Domains) > 0 &&
		(req.Type == model.SiteTypeBinary || projectSiteFieldsRequested(req)) {
		if !validateProjectSiteFields(c, req) {
			return
		}
		workDir := strings.TrimSpace(workDirOf(req))
		if req.Type == model.SiteTypeBinary {
			// binary:workDir 可选,缺省兜底 ~/apps/<主域名归一化>(自动创建)
			var err error
			workDir, err = s.binaryWorkDir(viewerFrom(c), req.Domains[0], workDirOf(req))
			if err != nil {
				respondErr(c, err)
				return
			}
		} else {
			// 项目类型:workDir 必填(绝对路径,Clean 后不含 ".."、非根目录,≤256 字符)
			if workDir == "" {
				fail(c, http.StatusBadRequest, "项目站点需要工作目录")
				return
			}
			cleaned := filepath.Clean(workDir)
			if !filepath.IsAbs(cleaned) {
				fail(c, http.StatusBadRequest, "工作目录必须为绝对路径")
				return
			}
			if cleaned == string(filepath.Separator) {
				fail(c, http.StatusBadRequest, "工作目录不能为根目录")
				return
			}
			if len(cleaned) > 256 {
				fail(c, http.StatusBadRequest, "工作目录不能超过 256 个字符")
				return
			}
			workDir = cleaned
		}
		// runtimeId:须存在且 ready;项目类型要求环境名与站点类型一致(binary 不限 name)
		if req.RuntimeID != nil {
			rt, err := s.Panel.Runtimes.Get(*req.RuntimeID)
			if err != nil {
				fail(c, http.StatusBadRequest, "运行环境不存在")
				return
			}
			if rt.Status != model.RuntimeStatusReady {
				fail(c, http.StatusBadRequest, fmt.Sprintf("运行环境未就绪: %s %s(%s)", rt.Name, rt.Version, rt.Status))
				return
			}
			if req.Type != model.SiteTypeBinary && rt.Name != req.Type {
				fail(c, http.StatusBadRequest, fmt.Sprintf("运行环境不匹配: %s 站点需要 %s 运行环境", req.Type, req.Type))
				return
			}
		}
		// 未指定 runtimeId 的项目类型:尝试解析该类型默认 ready 运行环境(「系统默认环境」
		// 优先用面板默认版本,保证启动 PATH 与依赖安装落在正确解释器;无默认环境则退回系统 PATH)
		runtimeID := req.RuntimeID
		if runtimeID == nil && req.Type != model.SiteTypeBinary {
			if rt, err := s.Panel.Runtimes.DefaultReady(req.Type); err == nil {
				runtimeID = &rt.ID
			}
		}
		// env:≤50 项
		var env []model.EnvVar
		if req.Env != nil {
			if len(*req.Env) > 50 {
				fail(c, http.StatusBadRequest, "环境变量不能超过 50 项")
				return
			}
			env = *req.Env
		}
		// v0.12:runUser / envFile 校验与透传(空值=不设置)
		runUser, envFile := "", ""
		if req.RunUser != nil {
			runUser = strings.TrimSpace(*req.RunUser)
		}
		if req.EnvFile != nil {
			envFile = strings.TrimSpace(*req.EnvFile)
		}
		if msg := validateRunUserEnvFile(runUser, envFile); msg != "" {
			fail(c, http.StatusBadRequest, msg)
			return
		}
		autoRestart := req.AutoRestart != nil && *req.AutoRestart
		// useVenv:仅 type=python 允许,且必须显式指定 python 运行环境(默认解析不算)
		useVenv := false
		venvPath := ""
		if req.UseVenv != nil && *req.UseVenv {
			if req.Type != model.SiteTypePython {
				fail(c, http.StatusBadRequest, "仅 Python 站点支持虚拟环境")
				return
			}
			if runtimeID == nil {
				fail(c, http.StatusBadRequest, "使用虚拟环境必须指定 Python 运行环境")
				return
			}
			useVenv = true
			venvPath = filepath.Join(workDir, ".venv")
		}
		installDeps := req.InstallDeps != nil && *req.InstallDeps
		// CreateFor:应用归属创建者;用 Create(user_id=0)会被多用户迁移回填给首个 admin
		app, _, err := s.Panel.Apps.CreateFor(viewerFrom(c), service.AppSpec{
			Mode:        model.AppModeLocal,
			Name:        req.Domains[0],
			Command:     strings.TrimSpace(*req.Command),
			Workdir:     workDir,
			RuntimeID:   runtimeID,
			Env:         env,
			VenvPath:    venvPath,
			RunUser:     runUser,
			EnvFile:     envFile,
			AutoRestart: autoRestart,
			AutoStart:   true,
		})
		if err != nil {
			respondErr(c, err)
			return
		}
		linkedApp = app
		appID := app.ID
		site.UpstreamAppID = &appID
		site.Upstream = fmt.Sprintf("127.0.0.1:%d", *req.Port)
		if useVenv || installDeps {
			initTask, err = s.Panel.Apps.StartProjectInit(viewerFrom(c), app, service.ProjectInitOptions{
				CreateVenv:  useVenv,
				InstallDeps: installDeps,
				AutoStart:   true,
				RuntimeName: req.Type,
			})
			if err != nil {
				// 任务发起失败:站点尚未创建,回滚刚建的应用避免孤儿
				if _, _, uerr := s.Panel.Apps.Operate(viewerFrom(c), app, "uninstall"); uerr != nil {
					log.Printf("[litepanel] 初始化任务发起失败,回滚卸载应用 %d 失败: %v", app.ID, uerr)
				}
				respondErr(c, err)
				return
			}
		}
	}
	created, err := s.Panel.Websites.CreateSite(viewerFrom(c), site)
	if err != nil {
		if linkedApp != nil {
			if _, _, uerr := s.Panel.Apps.Operate(viewerFrom(c), linkedApp, "uninstall"); uerr != nil {
				log.Printf("[litepanel] 站点创建失败,回滚卸载应用 %d 失败: %v", linkedApp.ID, uerr)
			}
		}
		respondErr(c, err)
		return
	}
	s.audit(c, "site.create", "site", &created.ID, siteTargetName(created), "")
	// v0.12:项目站点按需在防火墙放行端口(best-effort,失败仅记日志,不影响建站响应);
	// 放行成功回写 site.open_port 标记,删除站点时仅对有标记的站点回收规则
	if linkedApp != nil && req.OpenPort != nil && *req.OpenPort && req.Port != nil {
		if err := s.Panel.Firewall.AddRule(c.Request.Context(), service.FirewallRuleSpec{
			Action: "allow", Port: *req.Port, Proto: "tcp", Comment: req.Domains[0],
		}); err != nil {
			log.Printf("[litepanel] 站点 %d 放行端口 %d/tcp 失败(忽略): %v", created.ID, *req.Port, err)
		} else if err := s.Panel.Websites.MarkSiteOpenPort(created.ID, true); err != nil {
			log.Printf("[litepanel] 站点 %d 记录放行标记失败(忽略): %v", created.ID, err)
		}
	}
	if linkedApp != nil {
		if initTask != nil {
			ok(c, gin.H{"site": created, "appId": linkedApp.ID, "taskId": initTask.ID})
			return
		}
		// 无 venv 且不装依赖:同步启动(失败仅记日志,应用状态由 Start 错误路径/monitor 落库)
		if _, _, serr := s.Panel.Apps.Operate(viewerFrom(c), linkedApp, "start"); serr != nil {
			log.Printf("[litepanel] 站点 %d 关联应用 %d 启动失败: %v", created.ID, linkedApp.ID, serr)
		}
		ok(c, gin.H{"site": created, "appId": linkedApp.ID})
		return
	}
	ok(c, gin.H{"site": created})
}

// projectSiteFieldsRequested 项目类型请求是否携带任一项目字段(触发「建站即建应用」编排)。
// command/port 旧契约里仅 binary 读取、其他类型忽略,故出现即视为新式项目站点请求。
func projectSiteFieldsRequested(req createSiteRequest) bool {
	return req.Command != nil || req.Port != nil || req.RuntimeID != nil ||
		req.Env != nil || (req.UseVenv != nil && *req.UseVenv) || (req.InstallDeps != nil && *req.InstallDeps)
}

// validateProjectSiteFields 项目类型站点专有字段校验(v0.10.1 binary,v0.11 推广):
// command 必填(TrimSpace 非空,≤500 字符)、port 必填 1-65535;workDir 仅 binary 可选
// (项目类型在 createSite 内另行必填校验)。违反时写出 400 envelope 并返回 false。
func validateProjectSiteFields(c *gin.Context, req createSiteRequest) bool {
	if req.Command == nil || strings.TrimSpace(*req.Command) == "" {
		if req.Type == model.SiteTypeBinary {
			fail(c, http.StatusBadRequest, "二进制站点需要启动命令")
		} else {
			fail(c, http.StatusBadRequest, "项目站点需要启动命令")
		}
		return false
	}
	if len(strings.TrimSpace(*req.Command)) > 500 {
		fail(c, http.StatusBadRequest, "启动命令不能超过 500 个字符")
		return false
	}
	if req.Port == nil || *req.Port < 1 || *req.Port > 65535 {
		fail(c, http.StatusBadRequest, "监听端口需在 1-65535")
		return false
	}
	return true
}

// workDirOf binary 请求的工作目录(可选,nil → 空串,交由 binaryWorkDir 兜底)。
func workDirOf(req createSiteRequest) string {
	if req.WorkDir == nil {
		return ""
	}
	return *req.WorkDir
}

// binaryWorkDir binary 站点工作目录:请求给空时兜底 ~/apps/<主域名归一化>
// (local 应用链路强制工作目录存在,故此处创建;目录名只保留文件系统安全字符)。
func (s *Server) binaryWorkDir(viewer *service.Viewer, domain, workDir string) (string, error) {
	if strings.TrimSpace(workDir) != "" {
		return workDir, nil
	}
	var b strings.Builder
	for _, r := range domain {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	name := b.String()
	if name == "" || name == "." || name == ".." {
		return "", service.Errf(400, "主域名无法派生工作目录,请手动指定工作目录")
	}
	dir := filepath.Join(s.Panel.Websites.HomeDir(viewer), "apps", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", service.Errf(500, "创建工作目录失败: %v", err)
	}
	return dir, nil
}

// siteTargetName 审计用目标名(主域名)。
func siteTargetName(site *model.Site) string {
	if len(site.Domains) > 0 {
		return site.Domains[0]
	}
	return ""
}

func (s *Server) getSite(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, site)
}

func (s *Server) updateSite(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req updateSiteRequest
	if !bindJSON(c, &req) {
		return
	}
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	// v0.7:被共享者需含 manage 权限(归属人/admin 恒全权限)
	if !s.Panel.Websites.SitePerms(viewerFrom(c), site).Manage {
		fail(c, http.StatusForbidden, "无权修改该站点")
		return
	}
	updated, err := s.Panel.Websites.UpdateSite(site, service.SiteUpdate{
		Domains:       req.Domains,
		Type:          req.Type,
		Remark:        req.Remark,
		UpstreamAppID: req.UpstreamAppID,
		Upstream:      req.Upstream,
		Root:          req.Root,
		HTTPSMode:     req.HTTPSMode,
		ListenPort:    req.ListenPort,
		HttpsPort:     req.HttpsPort,
		CertPath:      req.CertPath,
		KeyPath:       req.KeyPath,
		Enabled:       req.Enabled,
		RunDir:        req.RunDir,
		OpenBasedir:   req.OpenBasedir,
		PHPVersion:    req.PHPVersion,
		IndexDocs:     req.IndexDocs,
		RewriteName:   req.RewriteName,
		RewriteCustom: req.RewriteCustom,
		Redirects:     req.Redirects,
		ProxyRules:    req.ProxyRules,
		Hotlink:       req.Hotlink,
		AccessCtl:     req.AccessCtl,
		Waf:           req.Waf,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "site.update", "site", &id, siteTargetName(updated), "")
	ok(c, updated)
}

func (s *Server) operateSite(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req siteOperationRequest
	if !bindJSON(c, &req) {
		return
	}
	// v0.7:enable/disable 均视为修改,被共享者需含 manage 权限(归属人/admin 恒全权限)
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if !s.Panel.Websites.SitePerms(viewerFrom(c), site).Manage {
		fail(c, http.StatusForbidden, "无权修改该站点")
		return
	}
	updated, err := s.Panel.Websites.OperateSite(viewerFrom(c), id, req.Operation)
	if err != nil {
		respondErr(c, err)
		return
	}
	if req.Operation == "enable" || req.Operation == "disable" {
		s.audit(c, "site."+req.Operation, "site", &id, siteTargetName(updated), "")
	}
	ok(c, updated)
}

func (s *Server) deleteSite(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	// 先取站点(归属/共享校验 + 审计目标名),再删除
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	// v0.7:被共享者需含 delete 权限(归属人/admin 恒全权限)
	if !s.Panel.Websites.SitePerms(viewerFrom(c), site).Delete {
		fail(c, http.StatusForbidden, "无权删除该站点")
		return
	}
	if err := s.Panel.Websites.DeleteSite(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "site.delete", "site", &id, siteTargetName(site), "")
	// v0.12:项目类型站点删除后回收建站时放行的端口规则(best-effort,失败仅记日志)
	s.cleanupSiteFirewallRule(c.Request.Context(), site)
	ok(c, gin.H{"ok": true})
}

// cleanupSiteFirewallRule v0.12:项目类型站点删除后,回收建站时放行的端口规则(best-effort,
// 失败仅记日志)。仅对建站时放行成功(站点记录 open_port 标记)的站点执行,避免误动
// 存量站点/用户手动添加的规则;回收按规格删除(allow/<port>/tcp,ufw 与 iptables 同构,
// 规格删除不区分 Comment,建站后改主域名也能回收);none 模式无防火墙,跳过。
func (s *Server) cleanupSiteFirewallRule(ctx context.Context, site *model.Site) {
	if !model.IsProjectSiteType(site.Type) || !site.OpenPort {
		return
	}
	port := parseUpstreamPort(site.Upstream)
	if port <= 0 {
		return
	}
	st, err := s.Panel.Firewall.Status(ctx)
	if err != nil || st == nil {
		log.Printf("[litepanel] 删除站点 %d 回收端口规则失败(忽略): %v", site.ID, err)
		return
	}
	if st.Mode == service.FirewallModeNone {
		return
	}
	if err := s.Panel.Firewall.DeleteRule(ctx, service.FirewallRuleSpec{Action: "allow", Port: port, Proto: "tcp"}); err != nil {
		log.Printf("[litepanel] 删除站点 %d 回收端口 %d/tcp 规则失败(忽略): %v", site.ID, port, err)
	}
}

// parseUpstreamPort 从站点 Upstream 解析端口:取最后一个 ":" 之后的数字段
// (如 127.0.0.1:8021 → 8021);无 ":"、非数字或超出 1-65535 返回 0。
func parseUpstreamPort(upstream string) int {
	i := strings.LastIndexByte(upstream, ':')
	if i < 0 {
		return 0
	}
	p, err := strconv.Atoi(strings.TrimSpace(upstream[i+1:]))
	if err != nil || p < 1 || p > 65535 {
		return 0
	}
	return p
}

func (s *Server) siteDNSCheck(c *gin.Context) {
	result, err := s.Panel.Websites.DNSCheck(c.Query("domain"))
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, result)
}

// siteLogs 站点日志(权限=站点可见者:归属人/admin/含 view 的被共享者,不可见 → 404)。
// kind=access(缺省)读访问日志 <DataDir>/logs/sites/site-<id>.log,
// kind=error 读 Nginx 错误日志同目录 site-<id>-error.log,其他值 → 400。
// 路径只由数值 id 与 kind 白名单派生,不接受客户端路径,无穿越面。
// 文件可能不存在(旧站点/无流量/无错误):预创建目录与空文件,保证读取不报错(空日志返回空文本)。
func (s *Server) siteLogs(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	kind := c.Query("kind")
	if kind != "" && kind != "access" && kind != "error" {
		fail(c, http.StatusBadRequest, "kind 不合法:仅支持 access/error")
		return
	}
	if _, err := s.Panel.Websites.GetSite(viewerFrom(c), id); err != nil {
		respondErr(c, err)
		return
	}
	path := s.Panel.Websites.SiteLogPath(id)
	if kind == "error" {
		path = s.Panel.Websites.SiteErrorLogPath(id)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND, 0o644); err == nil {
			f.Close()
		}
	}
	if queryFollow(c) {
		streamTextFile(c, path, queryTail(c))
		return
	}
	plainTextFile(c, path, queryTail(c))
}

// sitePHPLogs 站点 PHP 错误日志(权限=站点可见者:归属人/admin/含 view 的被共享者,不可见 → 404)。
// 仅 type=php 站点有此日志,其余类型 → 404;文件可能尚不存在(未产生过 PHP 报错):
// 预创建目录与空文件,保证读取不报错。
func (s *Server) sitePHPLogs(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	if site.Type != model.SiteTypePHP {
		fail(c, http.StatusNotFound, "非 PHP 站点没有 PHP 错误日志")
		return
	}
	path := s.Panel.Websites.SitePHPLogPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		// 目录链权限逐级显式放开,保证 php-fpm worker 可穿越
		_ = os.Chmod(filepath.Dir(path), 0o755)
		_ = os.Chmod(filepath.Dir(filepath.Dir(path)), 0o755)
		// 预创建为 0666:文件由面板用户创建,php-fpm worker 是非特权用户(www-data 等),只追加
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND, 0o666); err == nil {
			_ = f.Chmod(0o666)
			f.Close()
		}
	}
	if queryFollow(c) {
		streamTextFile(c, path, queryTail(c))
		return
	}
	plainTextFile(c, path, queryTail(c))
}

// getSiteConfig 站点配置文件内容(权限=站点可见者:view;不可见 → 404)。
func (s *Server) getSiteConfig(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	conf, err := s.Panel.Websites.GetSiteConfig(site)
	if err != nil {
		respondErr(c, err)
		return
	}
	ok(c, conf)
}

// updateSiteConfig 保存站点配置文件(权限=manage):content 手改(validate 失败 500 不落盘,
// 置 rawMode=true)或 reset 重生成(rawMode=false);成功审计 site.config(detail=manual/reset)。
func (s *Server) updateSiteConfig(c *gin.Context) {
	id, valid := paramID(c)
	if !valid {
		return
	}
	var req updateSiteConfigRequest
	if !bindJSON(c, &req) {
		return
	}
	site, err := s.Panel.Websites.GetSite(viewerFrom(c), id)
	if err != nil {
		respondErr(c, err)
		return
	}
	// 与 PUT /sites/:id 同档:被共享者需含 manage 权限(归属人/admin 恒全权限)
	if !s.Panel.Websites.SitePerms(viewerFrom(c), site).Manage {
		fail(c, http.StatusForbidden, "无权修改该站点")
		return
	}
	detail := "manual"
	if req.Reset {
		detail = "reset"
	}
	conf, err := s.Panel.Websites.UpdateSiteConfig(site, service.UpdateSiteConfigRequest{
		Content: req.Content,
		Reset:   req.Reset,
	})
	if err != nil {
		respondErr(c, err)
		return
	}
	s.audit(c, "site.config", "site", &id, siteTargetName(site), detail)
	ok(c, gin.H{"ok": true, "rawMode": conf.RawMode, "content": conf.Content})
}

// rewriteTemplates 伪静态模板列表(认证即可)。
func (s *Server) rewriteTemplates(c *gin.Context) {
	ok(c, gin.H{"items": service.RewriteTemplates()})
}

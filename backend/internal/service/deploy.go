package service

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"litepanel/internal/model"
)

// 一键 deploy:源码准备(git 克隆/拉取、本地目录、二进制)→ 按 runtime 推导
// 构建与启动命令 → 建/更新应用并启动 → 建/更新反代站点绑域名 → HTTPS。
// 全程异步任务(TaskManager),逐步日志;失败停在失败步,错误信息含已完成步。
// 构建命令以用户身份执行(Tasks.ExecAs),工作目录限定在用户家目录内。

// DeploySource 部署来源。
type DeploySource struct {
	Kind string `json:"kind"` // git|dir|binary
	URL  string `json:"url"`  // kind=git:仓库地址
	Path string `json:"path"` // kind=dir|binary:家目录内路径(相对路径按家目录解析)
	Ref  string `json:"ref"`  // kind=git:分支/tag/commit(可选)
}

// DeployRequest POST /api/v1/deploy 请求体。
type DeployRequest struct {
	Name      string            `json:"name"`
	Source    DeploySource      `json:"source"`
	Runtime   string            `json:"runtime"` // go|node|python|java|binary|static|php
	Domain    string            `json:"domain"`
	Port      int               `json:"port"` // static/php 可省;其余必填,应用监听端口
	Env       map[string]string `json:"env"`
	HTTPSMode string            `json:"httpsMode"` // http|auto(空=http);manual 无证书参数,不支持
	Command   string            `json:"command"`   // 显式启动命令,优先于 runtime 推导
	Workdir   string            `json:"workdir"`   // 工作目录(家目录内;git 来源可为克隆目录相对子路径)
}

// deployTaskType 任务类型(不新增 model 常量,避免与并行改动冲突)。
const deployTaskType = "deploy"

var deployNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

var deployRuntimes = map[string]bool{
	"go": true, "node": true, "python": true, "java": true,
	"binary": true, "static": true, "php": true,
}

// deployPlan 校验通过后的部署计划(同步校验产物,任务内执行)。
type deployPlan struct {
	req       DeployRequest
	home      string
	workdir   string // 应用工作目录(绝对路径,家目录内);static/php 为站点根
	cloneDest string // git 克隆目标(仅 kind=git)
	sourceAbs string // dir/binary 来源绝对路径
	siteType  string
	needsApp  bool
}

// resolveInHome 把路径解析为家目录内绝对路径:相对路径按 base 解析,
// Clean 后必须位于 home 之内(防路径穿越),否则 400。
func resolveInHome(home, base, p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", Errf(400, "路径不能为空")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	cleaned := filepath.Clean(p)
	if cleaned != home && !pathWithin(home, cleaned) {
		return "", ErrfHint(400, "路径必须位于用户家目录内", "路径不在家目录内: %s", p)
	}
	return cleaned, nil
}

// validateDeploy 同步参数校验:违规直接 400,不建任务。
// 校验范围:名称/来源/runtime/域名/端口/httpsMode 组合、来源路径存在性与
// 家目录约束、域名是否已被他人占用。构建期才知道的问题(缺入口文件等)
// 在任务内失败并报告。
func (s *ApplyService) validateDeploy(viewer *Viewer, req DeployRequest) (*deployPlan, error) {
	plan := &deployPlan{req: req, home: s.Websites.HomeDir(viewer)}
	req.Name = strings.TrimSpace(req.Name)
	req.Domain = strings.TrimSpace(req.Domain)
	req.Command = strings.TrimSpace(req.Command)
	plan.req = req

	if !deployNameRe.MatchString(req.Name) || strings.Contains(req.Name, "..") {
		return nil, ErrfHint(400, "name 须为 1-64 字符字母数字开头,仅含字母数字 . _ -",
			"name 不合法: %s", req.Name)
	}
	if !deployRuntimes[req.Runtime] {
		return nil, ErrfHint(400, "runtime 支持 go|node|python|java|binary|static|php",
			"不支持的 runtime: %s", req.Runtime)
	}
	if req.Domain == "" || !validSiteEntry(req.Domain) {
		return nil, ErrfHint(400, "domain 须为合法域名或地址条目(如 example.com、:8080)",
			"domain 不合法: %s", req.Domain)
	}
	switch req.HTTPSMode {
	case "", model.SiteHTTPSModeHTTP:
		plan.req.HTTPSMode = model.SiteHTTPSModeHTTP
	case model.SiteHTTPSModeAuto:
	case model.SiteHTTPSModeManual:
		return nil, ErrfHint(400, "deploy 不带证书参数;请先以 http/auto 部署,再经站点设置上传证书切 manual",
			"httpsMode=manual 需要证书与私钥,deploy 不支持")
	default:
		return nil, ErrfHint(400, "httpsMode 支持 http|auto", "不支持的 httpsMode: %s", req.HTTPSMode)
	}
	if err := validateEnvMap(req.Env, "deploy "+req.Name); err != nil {
		return nil, err
	}
	plan.siteType = req.Runtime // runtime 与站点类型同名(go/node/python/java/binary/static/php)
	plan.needsApp = req.Runtime != "static" && req.Runtime != "php"
	if plan.needsApp && (req.Port < 1 || req.Port > 65535) {
		return nil, ErrfHint(400, "应用须监听 127.0.0.1:<port>,站点反代至它",
			"runtime=%s 必须指定 port(1-65535)", req.Runtime)
	}
	if err := validatePort(req.Port, "deploy "+req.Name); err != nil {
		return nil, err
	}

	switch req.Source.Kind {
	case "git":
		url := strings.TrimSpace(req.Source.URL)
		if url == "" {
			return nil, ErrfHint(400, "source.kind=git 需 source.url", "git 来源必须指定 url")
		}
		// 防 git 参数注入与危险传输(ext:: 可执行任意命令)
		if strings.HasPrefix(url, "-") || strings.Contains(url, "ext::") || strings.ContainsAny(url, " \t\r\n") {
			return nil, Errf(400, "git url 不合法: %s", url)
		}
		if ref := strings.TrimSpace(req.Source.Ref); ref != "" &&
			(strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\r\n~^:?*[\\")) {
			return nil, Errf(400, "git ref 不合法: %s", ref)
		}
		plan.cloneDest = filepath.Join(plan.home, "apps", req.Name)
		plan.workdir = plan.cloneDest
	case "dir":
		abs, err := resolveInHome(plan.home, plan.home, req.Source.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return nil, ErrfHint(400, "source.path 须为家目录内已存在的目录", "目录不存在: %s", abs)
		}
		plan.sourceAbs = abs
		plan.workdir = abs
	case "binary":
		if req.Runtime != "binary" {
			return nil, ErrfHint(400, "二进制来源请用 runtime=binary", "source.kind=binary 仅支持 runtime=binary")
		}
		abs, err := resolveInHome(plan.home, plan.home, req.Source.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			return nil, ErrfHint(400, "source.path 须为家目录内已存在的文件", "二进制文件不存在: %s", abs)
		}
		if info.Mode()&0o111 == 0 {
			return nil, ErrfHint(400, "先 chmod +x 该文件,或检查路径是否正确", "二进制文件不可执行: %s", abs)
		}
		plan.sourceAbs = abs
		plan.workdir = filepath.Dir(abs)
	default:
		return nil, ErrfHint(400, "source.kind 支持 git|dir|binary", "不支持的 source.kind: %s", req.Source.Kind)
	}
	if !plan.needsApp && req.Source.Kind == "binary" {
		return nil, Errf(400, "runtime=%s 不支持 binary 来源", req.Runtime)
	}
	if strings.TrimSpace(req.Workdir) != "" {
		base := plan.home
		if req.Source.Kind == "git" {
			base = plan.cloneDest // git 来源的相对 workdir 按克隆目录解析
		}
		abs, err := resolveInHome(plan.home, base, req.Workdir)
		if err != nil {
			return nil, err
		}
		plan.workdir = abs
	}

	// 域名被他人占用时同步拒绝(本人已有站点则任务内更新收敛)
	sites, err := s.Websites.ListSites(viewer)
	if err != nil {
		return nil, err
	}
	for i := range sites {
		for _, d := range sites[i].Domains {
			if d == req.Domain && sites[i].UserID != viewer.ID {
				return nil, ErrfHint(400, "换一个域名,或联系该站点归属人", "域名已被其他用户的站点使用: %s", req.Domain)
			}
		}
	}
	return plan, nil
}

// Deploy 受理一键部署:同步校验通过后建异步任务并返回任务 id。
func (s *ApplyService) Deploy(viewer *Viewer, req DeployRequest) (*model.Task, error) {
	if viewer == nil || viewer.ID == 0 {
		return nil, Errf(401, "未认证")
	}
	plan, err := s.validateDeploy(viewer, req)
	if err != nil {
		return nil, err
	}
	task, err := s.Tasks.CreateFor(viewer, deployTaskType,
		fmt.Sprintf("部署 %s(%s → %s)", plan.req.Name, plan.req.Runtime, plan.req.Domain), "deploy", nil)
	if err != nil {
		return nil, err
	}
	s.Tasks.Run(task, func(ctx context.Context, log *TaskLogger) error {
		return s.runDeploy(ctx, log, task.ID, viewer, plan)
	})
	return task, nil
}

// deployRunner 任务内执行状态:逐步记录已完成步,失败时拼进错误信息。
type deployRunner struct {
	s       *ApplyService
	ctx     context.Context
	log     *TaskLogger
	taskID  uint
	viewer  *Viewer
	plan    *deployPlan
	done    []string
	appID   uint
	siteID  uint
	command string
}

func (r *deployRunner) step(name string, fn func() error) error {
	r.log.Logf("== 步骤 %s ==", name)
	if err := fn(); err != nil {
		done := "无"
		if len(r.done) > 0 {
			done = strings.Join(r.done, ", ")
		}
		return fmt.Errorf("部署失败(已完成: %s;失败步: %s): %w", done, name, err)
	}
	r.done = append(r.done, name)
	return nil
}

// execAs 以用户身份在 workdir 执行 shell 命令,输出进任务日志。
func (r *deployRunner) execAs(dir, shellCmd string) error {
	r.log.Logf("$ %s", shellCmd)
	return r.s.Tasks.ExecAs(r.ctx, r.taskID, r.log, dir, os.Environ(), r.viewer.ID, "/bin/bash", "-c", shellCmd)
}

// execAsCapture 同 execAs,但同时捕获输出供解析(仍写入任务日志)。
func (r *deployRunner) execAsCapture(dir, shellCmd string) (string, error) {
	var buf bytes.Buffer
	r.log.Logf("$ %s", shellCmd)
	err := r.s.Tasks.ExecAs(r.ctx, r.taskID, io.MultiWriter(r.log, &buf), dir, os.Environ(), r.viewer.ID, "/bin/bash", "-c", shellCmd)
	return buf.String(), err
}

// shellQuote 单引号包裹 shell 参数。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func (s *ApplyService) runDeploy(ctx context.Context, log *TaskLogger, taskID uint, viewer *Viewer, plan *deployPlan) error {
	r := &deployRunner{s: s, ctx: ctx, log: log, taskID: taskID, viewer: viewer, plan: plan}
	req := plan.req
	log.Logf("部署 %s: runtime=%s source=%s domain=%s port=%d httpsMode=%s workdir=%s",
		req.Name, req.Runtime, req.Source.Kind, req.Domain, req.Port, req.HTTPSMode, plan.workdir)

	if err := r.step("准备源码", r.prepareSource); err != nil {
		return err
	}
	if plan.needsApp {
		if err := r.step("构建/安装依赖", r.build); err != nil {
			return err
		}
		if err := r.step("创建/更新应用并启动", r.upsertAppAndStart); err != nil {
			return err
		}
	}
	if err := r.step("创建/更新站点", r.upsertSite); err != nil {
		return err
	}
	if req.HTTPSMode == model.SiteHTTPSModeAuto {
		// 证书签发由站点管线异步完成(applyConfig → ensureAutoCertsAsync),此处仅说明
		log.Logf("HTTPS auto:证书由面板异步签发/续期(DNS 须已解析到本机),签发前站点以 HTTP 提供服务")
	}
	log.Logf("部署完成: %s → %s(应用 id=%d 站点 id=%d)", req.Name, req.Domain, r.appID, r.siteID)
	if s.Audit != nil {
		var targetID *uint
		if r.appID != 0 {
			targetID = &r.appID
		}
		s.Audit.Record(viewer, "deploy", "app", targetID, req.Name,
			fmt.Sprintf("runtime=%s source=%s domain=%s port=%d httpsMode=%s siteId=%d",
				req.Runtime, req.Source.Kind, req.Domain, req.Port, req.HTTPSMode, r.siteID))
	}
	return nil
}

// prepareSource git 克隆/拉取,或校验本地目录/二进制(同步校验已查存在性,任务内复查)。
func (r *deployRunner) prepareSource() error {
	req := r.plan.req
	switch req.Source.Kind {
	case "git":
		dest := r.plan.cloneDest
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return fmt.Errorf("创建应用目录失败: %w", err)
		}
		if _, err := os.Stat(filepath.Join(dest, ".git")); err == nil {
			r.log.Logf("目录已存在且为 git 仓库,拉取更新: %s", dest)
			if err := r.execAs(dest, "git fetch --tags origin"); err != nil {
				return fmt.Errorf("git fetch 失败: %w", err)
			}
			if ref := strings.TrimSpace(req.Source.Ref); ref != "" {
				// 分支 ref 对齐远端;tag/commit 直接 checkout
				if _, err := r.execAsCapture(dest, "git rev-parse --verify --quiet "+shellQuote("origin/"+ref)); err == nil {
					if err := r.execAs(dest, "git checkout -B "+shellQuote(ref)+" "+shellQuote("origin/"+ref)); err != nil {
						return fmt.Errorf("git checkout %s 失败: %w", ref, err)
					}
				} else if err := r.execAs(dest, "git checkout "+shellQuote(ref)); err != nil {
					return fmt.Errorf("git checkout %s 失败: %w", ref, err)
				}
			} else if err := r.execAs(dest, "git pull --ff-only"); err != nil {
				return fmt.Errorf("git pull 失败(本地有改动或分支分叉,请到目录处理): %w", err)
			}
		} else if _, err := os.Stat(dest); err == nil {
			return fmt.Errorf("目标目录已存在但不是 git 仓库: %s(请改名或清理后重试)", dest)
		} else {
			clone := "git clone"
			if ref := strings.TrimSpace(req.Source.Ref); ref != "" {
				clone += " --branch " + shellQuote(ref)
			}
			clone += " -- " + shellQuote(strings.TrimSpace(req.Source.URL)) + " " + shellQuote(dest)
			if err := r.execAs(filepath.Dir(dest), clone); err != nil {
				return fmt.Errorf("git clone 失败: %w", err)
			}
		}
	case "dir":
		if info, err := os.Stat(r.plan.sourceAbs); err != nil || !info.IsDir() {
			return fmt.Errorf("目录不存在: %s", r.plan.sourceAbs)
		}
		r.log.Logf("使用本地目录: %s", r.plan.sourceAbs)
	case "binary":
		info, err := os.Stat(r.plan.sourceAbs)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			return fmt.Errorf("二进制文件不存在或不可执行: %s", r.plan.sourceAbs)
		}
		r.log.Logf("使用二进制: %s", r.plan.sourceAbs)
	}
	if info, err := os.Stat(r.plan.workdir); err != nil || !info.IsDir() {
		return fmt.Errorf("工作目录不存在: %s", r.plan.workdir)
	}
	return nil
}

// build 按 runtime 执行构建/依赖安装并推导启动命令(command 显式给出时优先,
// 但依赖安装仍执行;go build 在显式 command 时跳过)。
func (r *deployRunner) build() error {
	req := r.plan.req
	workdir := r.plan.workdir
	explicit := req.Command
	fileExists := func(name string) bool {
		info, err := os.Stat(filepath.Join(workdir, name))
		return err == nil && !info.IsDir()
	}
	switch req.Runtime {
	case "go":
		if explicit != "" {
			r.command = explicit
			r.log.Logf("使用显式启动命令,跳过 go build: %s", explicit)
			return nil
		}
		if fileExists("go.mod") {
			bin := req.Name
			if err := r.execAs(workdir, "go build -o "+shellQuote(bin)+" ."); err != nil {
				return fmt.Errorf("go build 失败: %w", err)
			}
			r.command = "./" + bin
		} else if fileExists("main.go") {
			r.command = "go run main.go"
			r.log.Logf("无 go.mod,使用 go run main.go")
		} else {
			return fmt.Errorf("未找到 go.mod 或 main.go,请指定 command 或调整 workdir")
		}
	case "node":
		if fileExists("package-lock.json") {
			if err := r.execAs(workdir, "npm ci"); err != nil {
				return fmt.Errorf("npm ci 失败: %w", err)
			}
		} else if fileExists("package.json") {
			if err := r.execAs(workdir, "npm install"); err != nil {
				return fmt.Errorf("npm install 失败: %w", err)
			}
		} else if explicit == "" {
			return fmt.Errorf("未找到 package.json,请指定 command 或调整 workdir")
		}
		r.command = explicit
		if r.command == "" {
			r.command = "npm start"
		}
	case "python":
		if fileExists("requirements.txt") {
			if err := r.execAs(workdir, "python3 -m pip install -r requirements.txt"); err != nil {
				return fmt.Errorf("pip install 失败: %w", err)
			}
		} else {
			r.log.Logf("无 requirements.txt,跳过依赖安装")
		}
		r.command = explicit
		if r.command == "" {
			switch {
			case fileExists("main.py"):
				r.command = "python3 main.py"
			case fileExists("app.py"):
				r.command = "python3 app.py"
			default:
				return fmt.Errorf("未找到 main.py/app.py,请指定 command 或调整 workdir")
			}
		}
	case "java":
		r.command = explicit
		if r.command == "" {
			jar := findJar(workdir)
			if jar == "" {
				// 无现成 jar 时尝试 Maven/Gradle 构建
				switch {
				case fileExists("pom.xml"):
					if err := r.execAs(workdir, "mvn -q package -DskipTests"); err != nil {
						return fmt.Errorf("mvn package 失败: %w", err)
					}
				case fileExists("gradlew"):
					if err := r.execAs(workdir, "./gradlew build -x test"); err != nil {
						return fmt.Errorf("gradle build 失败: %w", err)
					}
				case fileExists("build.gradle") || fileExists("build.gradle.kts"):
					if err := r.execAs(workdir, "gradle build -x test"); err != nil {
						return fmt.Errorf("gradle build 失败: %w", err)
					}
				}
				jar = findJar(workdir)
			}
			if jar == "" {
				return fmt.Errorf("未找到可运行 jar,请指定 command 或调整 workdir")
			}
			rel, err := filepath.Rel(workdir, jar)
			if err != nil {
				rel = jar
			}
			r.command = "java -jar " + shellQuote(rel)
		}
	case "binary":
		r.command = explicit
		if r.command == "" {
			if req.Source.Kind == "binary" {
				r.command = shellQuote(r.plan.sourceAbs)
			} else if info, err := os.Stat(filepath.Join(workdir, req.Name)); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				r.command = "./" + req.Name
			} else {
				return fmt.Errorf("未找到可执行文件 ./%s,请指定 command", req.Name)
			}
		}
	}
	r.log.Logf("启动命令: %s(工作目录 %s)", r.command, workdir)
	return nil
}

// findJar 在 workdir 及 target/build/libs 下找可运行 jar(排除 sources/javadoc)。
func findJar(workdir string) string {
	var candidates []string
	for _, dir := range []string{workdir, filepath.Join(workdir, "target"), filepath.Join(workdir, "build", "libs")} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".jar") ||
				strings.HasSuffix(name, "-sources.jar") || strings.HasSuffix(name, "-javadoc.jar") {
				continue
			}
			candidates = append(candidates, filepath.Join(dir, name))
		}
	}
	if len(candidates) == 0 {
		return ""
	}
	sort.Strings(candidates)
	return candidates[0]
}

// upsertAppAndStart 建/更新本人同名 local 应用并启动(已运行则重启以加载新构建)。
func (r *deployRunner) upsertAppAndStart() error {
	req := r.plan.req
	env := map[string]string{}
	for k, v := range req.Env {
		env[k] = v
	}
	if existing, ok := env["PORT"]; ok && existing != strconv.Itoa(req.Port) {
		r.log.Logf("env.PORT=%s 与 port=%d 不一致,以 port 为准覆盖", existing, req.Port)
	}
	env["PORT"] = strconv.Itoa(req.Port)
	envList := envMapToList(env)

	apps, err := r.s.ownApps(r.viewer)
	if err != nil {
		return err
	}
	var existing *model.App
	for i := range apps {
		if apps[i].Name == req.Name {
			existing = &apps[i]
			break
		}
	}
	autoStart := true
	var app *model.App
	if existing == nil {
		spec := AppSpec{
			Name: req.Name, Mode: model.AppModeLocal, Command: r.command,
			Workdir: r.plan.workdir, Env: envList, AutoStart: autoStart,
		}
		if r.s.Runtimes != nil {
			if rt, err := r.s.Runtimes.DefaultReady(req.Runtime); err == nil {
				spec.RuntimeID = &rt.ID
				r.log.Logf("关联默认运行环境 %s %s", rt.Name, rt.Version)
			}
		}
		created, _, err := r.s.Apps.CreateFor(r.viewer, spec)
		if err != nil {
			return fmt.Errorf("创建应用失败: %w", err)
		}
		app = created
		r.log.Logf("应用已创建: %s(id=%d)", app.Name, app.ID)
	} else {
		if existing.Mode != model.AppModeLocal {
			return fmt.Errorf("已有同名应用 %s 为 %s 类型,deploy 仅管理 local 应用,请改名", req.Name, existing.Mode)
		}
		app = existing
		if _, err := r.s.Apps.Update(app, AppUpdate{
			Command: &r.command, Workdir: &r.plan.workdir, Env: &envList, Autostart: &autoStart,
		}); err != nil {
			return fmt.Errorf("更新应用失败: %w", err)
		}
		r.log.Logf("应用已更新: %s(id=%d,状态 %s)", app.Name, app.ID, app.Status)
	}
	r.appID = app.ID

	op := "start"
	if app.Status == model.AppStatusRunning {
		op = "restart"
	}
	if _, _, err := r.s.Apps.Operate(r.viewer, app, op); err != nil {
		return fmt.Errorf("%s 应用失败: %w", op, err)
	}
	r.log.Logf("应用已%s,监听端口 %d", map[string]string{"start": "启动", "restart": "重启"}[op], req.Port)
	return nil
}

// upsertSite 建/更新本人同主域名站点:项目类型反代关联应用,static/php 用源码目录为根。
func (r *deployRunner) upsertSite() error {
	req := r.plan.req
	sites, err := r.s.ownSites(r.viewer)
	if err != nil {
		return err
	}
	var existing *model.Site
	for i := range sites {
		if len(sites[i].Domains) > 0 && sites[i].Domains[0] == req.Domain {
			existing = &sites[i]
			break
		}
	}
	upstream := ""
	if r.plan.needsApp {
		upstream = fmt.Sprintf("127.0.0.1:%d", req.Port)
	}
	if existing == nil {
		site := &model.Site{
			Domains:   []string{req.Domain},
			Type:      r.plan.siteType,
			HTTPSMode: req.HTTPSMode,
			Enabled:   true,
			Remark:    "deploy:" + req.Name,
		}
		if r.plan.needsApp {
			site.Upstream = upstream
			appID := r.appID
			site.UpstreamAppID = &appID
		} else {
			site.Root = r.plan.workdir
		}
		created, err := r.s.Websites.CreateSite(r.viewer, site)
		if err != nil {
			return fmt.Errorf("创建站点失败: %w", err)
		}
		r.siteID = created.ID
		r.log.Logf("站点已创建: %s(id=%d type=%s httpsMode=%s)", req.Domain, created.ID, created.Type, created.HTTPSMode)
		return nil
	}
	if existing.Type != r.plan.siteType {
		return fmt.Errorf("已有站点 %s 类型为 %s,与 runtime %s 不一致,请换域名或先删除站点",
			req.Domain, existing.Type, req.Runtime)
	}
	upd := SiteUpdate{HTTPSMode: &req.HTTPSMode}
	enabled := true
	upd.Enabled = &enabled
	if r.plan.needsApp {
		upd.Upstream = &upstream
		appID := r.appID
		upd.UpstreamAppID = NullableUint{Set: true, Value: &appID}
	} else {
		upd.Root = &r.plan.workdir
	}
	updated, err := r.s.Websites.UpdateSite(existing, upd)
	if err != nil {
		return fmt.Errorf("更新站点失败: %w", err)
	}
	r.siteID = updated.ID
	r.log.Logf("站点已更新: %s(id=%d httpsMode=%s)", req.Domain, updated.ID, updated.HTTPSMode)
	return nil
}

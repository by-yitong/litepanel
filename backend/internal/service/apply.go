package service

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"litepanel/internal/model"
)

// 声明式清单 apply + 一键 deploy 的编排服务。
//
// 设计约束(与既有面板模型对齐):
//   - 只作用于 viewer 本人资源(user_id = viewer.ID),admin 也不跨用户收敛;
//     应用按 name 匹配(每用户内唯一),站点按主域名(domains[0])匹配。
//   - 所有写操作走既有 service(AppService.CreateFor/Update/Operate、
//     WebsiteService.CreateSite/UpdateSite/DeleteSite),复用其校验与 Nginx 管线,
//     不直接写 DB、不手改 nginx 配置、不 nohup 裸跑进程。
//   - manifest 中未写的字段分两类:指针/映射类(autoStart、env、remark、enabled)
//     缺省 = 不管理(更新时不比对);字符串类(command/workdir/image/upstream/root/
//     httpsMode)空串 = 不管理,创建时按既有规则校验/兜底。
//   - env 给出时为全量期望集(多余键会被删除);app.port 对 local 应用注入
//     env PORT=<port>,对 docker 应用映射为 ports=[{host:port,container:port,tcp}]。

// ManifestApp 清单中的应用声明。
type ManifestApp struct {
	Name      string            `json:"name"`
	Type      string            `json:"type"` // local | docker(空=local)
	Command   string            `json:"command"`
	Workdir   string            `json:"workdir"`
	Port      int               `json:"port"`
	Env       map[string]string `json:"env"`
	AutoStart *bool             `json:"autoStart"`
	Image     string            `json:"image"`
}

// ManifestSite 清单中的站点声明。
type ManifestSite struct {
	Name      string            `json:"name"` // 仅作 plan 展示名,匹配恒按主域名
	Domains   []string          `json:"domains"`
	Type      string            `json:"type"` // proxy|static|php|binary|go|python|java|node
	Upstream  string            `json:"upstream"`
	Root      string            `json:"root"`
	HTTPSMode string            `json:"httpsMode"` // http|auto|manual(空:创建默认 http,更新不管理)
	Command   string            `json:"command"`   // 项目类型(binary/go/python/java/node)关联应用启动命令
	Workdir   string            `json:"workdir"`   // 项目类型关联应用工作目录
	Port      int               `json:"port"`      // 项目类型监听端口 / proxy 上游端口(upstream 缺省时派生 127.0.0.1:<port>)
	Env       map[string]string `json:"env"`       // 项目类型关联应用环境变量
	Remark    *string           `json:"remark"`
	Enabled   *bool             `json:"enabled"`
}

// Manifest 声明式清单。
type Manifest struct {
	Apps  []ManifestApp  `json:"apps"`
	Sites []ManifestSite `json:"sites"`
}

// ApplyRequest POST /api/v1/apply 请求体。
type ApplyRequest struct {
	Manifest Manifest `json:"manifest"`
	DryRun   bool     `json:"dryRun"`
	Prune    bool     `json:"prune"`
}

// PlanItem 一条收敛计划。
type PlanItem struct {
	Action  string   `json:"action"` // create|update|noop|delete
	Kind    string   `json:"kind"`   // app|site
	Name    string   `json:"name"`
	Changes []string `json:"changes"`
}

// ApplyResultItem 一条计划的执行结果(与 plan 同序;dryRun 时 results 为空数组)。
type ApplyResultItem struct {
	Action  string `json:"action"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	ID      uint   `json:"id,omitempty"`
	TaskID  uint   `json:"taskId,omitempty"` // 异步动作(应用卸载/docker 安装)对应的任务
	Error   string `json:"error,omitempty"`
	Message string `json:"message,omitempty"`
}

// ApplyResponse POST /api/v1/apply 响应体。
type ApplyResponse struct {
	Plan    []PlanItem        `json:"plan"`
	Applied bool              `json:"applied"`
	Results []ApplyResultItem `json:"results"`
}

// ApplyService apply/deploy 编排(无状态,按请求构造;依赖全部为既有 service)。
type ApplyService struct {
	Apps     *AppService
	Websites *WebsiteService
	Tasks    *TaskManager
	Runtimes *RuntimeService // 可为 nil(deploy 时跳过默认运行环境解析)
	Audit    *AuditService   // 可为 nil
}

// NewApplyService 构造编排服务。
func NewApplyService(apps *AppService, websites *WebsiteService, tasks *TaskManager, runtimes *RuntimeService, audit *AuditService) *ApplyService {
	return &ApplyService{Apps: apps, Websites: websites, Tasks: tasks, Runtimes: runtimes, Audit: audit}
}

// planStep 计划条目 + 执行闭包所需上下文。
type planStep struct {
	item    PlanItem
	execute func() ApplyResultItem // nil 表示 noop(无需执行)
}

// ownApps viewer 本人应用(按 id 升序)。
func (s *ApplyService) ownApps(viewer *Viewer) ([]model.App, error) {
	apps, err := s.Apps.List(viewer)
	if err != nil {
		return nil, err
	}
	own := make([]model.App, 0, len(apps))
	for _, a := range apps {
		if a.UserID == viewer.ID {
			own = append(own, a)
		}
	}
	return own, nil
}

// ownSites viewer 本人站点(不含被共享站点)。
func (s *ApplyService) ownSites(viewer *Viewer) ([]model.Site, error) {
	sites, err := s.Websites.ListSites(viewer)
	if err != nil {
		return nil, err
	}
	own := make([]model.Site, 0, len(sites))
	for _, st := range sites {
		if st.UserID == viewer.ID {
			own = append(own, st)
		}
	}
	return own, nil
}

var envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func validateEnvMap(env map[string]string, where string) error {
	if len(env) > 50 {
		return ErrfHint(400, "env 最多 50 项", "%s: env 不能超过 50 项", where)
	}
	for k := range env {
		if !envKeyRe.MatchString(k) {
			return ErrfHint(400, "env 键名须为字母/下划线开头,仅含字母数字下划线", "%s: env 键名不合法: %s", where, k)
		}
	}
	return nil
}

func validatePort(port int, where string) error {
	if port < 0 || port > 65535 {
		return ErrfHint(400, "port 取值 1-65535,0 表示不指定", "%s: port 需在 1-65535", where)
	}
	return nil
}

var manifestSiteTypes = map[string]bool{
	model.SiteTypeProxy: true, model.SiteTypeStatic: true, model.SiteTypePHP: true,
	model.SiteTypeBinary: true, model.SiteTypeGo: true, model.SiteTypePython: true,
	model.SiteTypeJava: true, model.SiteTypeNode: true,
}

// validateManifest 清单结构校验(与现有资源无关的部分);违规整单 400,不产生 plan。
func validateManifest(m Manifest) error {
	seenApps := map[string]bool{}
	for i := range m.Apps {
		a := &m.Apps[i]
		a.Name = strings.TrimSpace(a.Name)
		if a.Name == "" {
			return ErrfHint(400, "每个 app 必须有 name(按 name 匹配已有应用)", "manifest.apps[%d]: name 必填", i)
		}
		if seenApps[a.Name] {
			return Errf(400, "manifest 中应用重名: %s", a.Name)
		}
		seenApps[a.Name] = true
		switch a.Type {
		case "", model.AppModeLocal:
			a.Type = model.AppModeLocal
		case model.AppModeDocker:
		default:
			return ErrfHint(400, "app.type 仅支持 local|docker", "app %s: 不支持的 type: %s", a.Name, a.Type)
		}
		if err := validatePort(a.Port, "app "+a.Name); err != nil {
			return err
		}
		if err := validateEnvMap(a.Env, "app "+a.Name); err != nil {
			return err
		}
	}
	seenDomains := map[string]bool{}
	for i := range m.Sites {
		st := &m.Sites[i]
		if len(st.Domains) == 0 || strings.TrimSpace(st.Domains[0]) == "" {
			return ErrfHint(400, "每个 site 必须有 domains,首项为主域名(按主域名匹配已有站点)", "manifest.sites[%d]: domains 必填", i)
		}
		for j := range st.Domains {
			st.Domains[j] = strings.TrimSpace(st.Domains[j])
		}
		if seenDomains[st.Domains[0]] {
			return Errf(400, "manifest 中站点主域名重复: %s", st.Domains[0])
		}
		seenDomains[st.Domains[0]] = true
		if !manifestSiteTypes[st.Type] {
			return ErrfHint(400, "site.type 支持 proxy|static|php|binary|go|python|java|node", "site %s: 不支持的 type: %s", st.Domains[0], st.Type)
		}
		switch st.HTTPSMode {
		case "", model.SiteHTTPSModeHTTP, model.SiteHTTPSModeAuto, model.SiteHTTPSModeManual:
		default:
			return ErrfHint(400, "httpsMode 支持 http|auto|manual", "site %s: 不支持的 httpsMode: %s", st.Domains[0], st.HTTPSMode)
		}
		if err := validatePort(st.Port, "site "+st.Domains[0]); err != nil {
			return err
		}
		if err := validateEnvMap(st.Env, "site "+st.Domains[0]); err != nil {
			return err
		}
	}
	return nil
}

// envListToMap 应用 env 列表转 map(重名后者胜)。
func envListToMap(list []model.EnvVar) map[string]string {
	out := make(map[string]string, len(list))
	for _, e := range list {
		out[e.Name] = e.Value
	}
	return out
}

// envMapToList env map 转列表(按键排序,保证落库与比对稳定)。
func envMapToList(m map[string]string) []model.EnvVar {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]model.EnvVar, 0, len(keys))
	for _, k := range keys {
		out = append(out, model.EnvVar{Name: k, Value: m[k]})
	}
	return out
}

// diffEnv 比对 env(值不回显,避免密钥进 plan/日志);返回变更描述。
func diffEnv(existing, desired map[string]string) []string {
	var changes []string
	keys := map[string]bool{}
	for k := range existing {
		keys[k] = true
	}
	for k := range desired {
		keys[k] = true
	}
	sorted := make([]string, 0, len(keys))
	for k := range keys {
		sorted = append(sorted, k)
	}
	sort.Strings(sorted)
	for _, k := range sorted {
		oldV, hadOld := existing[k]
		newV, hasNew := desired[k]
		switch {
		case hadOld && !hasNew:
			changes = append(changes, fmt.Sprintf("env.%s: 删除", k))
		case !hadOld && hasNew:
			changes = append(changes, fmt.Sprintf("env.%s: 新增", k))
		case oldV != newV:
			changes = append(changes, fmt.Sprintf("env.%s: 变更", k))
		}
	}
	return changes
}

func strChange(field, oldV, newV string) string {
	return fmt.Sprintf("%s: %q -> %q", field, oldV, newV)
}

// appDesiredEnv 计算应用期望 env:env 缺省(nil)时以现有为基底(不管理),
// port>0 且 local 时注入/覆盖 PORT。
func appDesiredEnv(spec ManifestApp, existing *model.App) (map[string]string, bool) {
	// 返回 (期望 env, 是否管理 env)
	if spec.Env == nil && !(spec.Port > 0 && spec.Type == model.AppModeLocal) {
		return nil, false
	}
	desired := map[string]string{}
	if spec.Env != nil {
		for k, v := range spec.Env {
			desired[k] = v
		}
	} else if existing != nil {
		desired = envListToMap(existing.Env)
	}
	if spec.Port > 0 && spec.Type == model.AppModeLocal {
		desired["PORT"] = strconv.Itoa(spec.Port)
	}
	return desired, true
}

// diffApp 比对清单应用与已有应用,返回变更描述与待应用的 AppUpdate。
func diffApp(spec ManifestApp, existing *model.App) ([]string, AppUpdate) {
	var changes []string
	upd := AppUpdate{}
	if spec.Command != "" && spec.Command != existing.Command {
		changes = append(changes, strChange("command", existing.Command, spec.Command))
		upd.Command = &spec.Command
	}
	if spec.Workdir != "" && spec.Workdir != existing.Workdir {
		changes = append(changes, strChange("workdir", existing.Workdir, spec.Workdir))
		upd.Workdir = &spec.Workdir
	}
	if spec.Image != "" && spec.Image != existing.Image {
		changes = append(changes, strChange("image", existing.Image, spec.Image))
		upd.Image = &spec.Image
	}
	if spec.AutoStart != nil && *spec.AutoStart != existing.Autostart {
		changes = append(changes, fmt.Sprintf("autoStart: %v -> %v", existing.Autostart, *spec.AutoStart))
		upd.Autostart = spec.AutoStart
	}
	if desired, managed := appDesiredEnv(spec, existing); managed {
		if envChanges := diffEnv(envListToMap(existing.Env), desired); len(envChanges) > 0 {
			changes = append(changes, envChanges...)
			list := envMapToList(desired)
			upd.Env = &list
		}
	}
	if spec.Port > 0 && spec.Type == model.AppModeDocker {
		want := []model.PortMapping{{Host: spec.Port, Container: spec.Port, Protocol: "tcp"}}
		if len(existing.Ports) != 1 || existing.Ports[0] != want[0] {
			changes = append(changes, fmt.Sprintf("ports: %v -> [{host:%d container:%d tcp}]", existing.Ports, spec.Port, spec.Port))
			upd.Ports = &want
		}
	}
	return changes, upd
}

// createAppSpec 清单应用转创建参数;缺必填项时返回带 hint 的 400(plan 阶段拦截)。
func createAppSpec(spec ManifestApp) (AppSpec, error) {
	out := AppSpec{
		Name:    spec.Name,
		Mode:    spec.Type,
		Image:   spec.Image,
		Command: spec.Command,
		Workdir: spec.Workdir,
	}
	if spec.AutoStart != nil {
		out.AutoStart = *spec.AutoStart
	} else if spec.Type == model.AppModeDocker {
		out.AutoStart = true // 与 POST /apps 默认一致
	}
	if desired, managed := appDesiredEnv(spec, nil); managed {
		out.Env = envMapToList(desired)
	}
	if spec.Port > 0 && spec.Type == model.AppModeDocker {
		out.Ports = []model.PortMapping{{Host: spec.Port, Container: spec.Port, Protocol: "tcp"}}
	}
	switch spec.Type {
	case model.AppModeLocal:
		if strings.TrimSpace(spec.Command) == "" {
			return out, ErrfHint(400, "local 应用创建需 command 与 workdir", "app %s: local 类型必须指定 command", spec.Name)
		}
		if strings.TrimSpace(spec.Workdir) == "" {
			return out, ErrfHint(400, "local 应用创建需 command 与 workdir", "app %s: local 类型必须指定 workdir", spec.Name)
		}
	case model.AppModeDocker:
		if strings.TrimSpace(spec.Image) == "" {
			return out, ErrfHint(400, "docker 应用创建需 image", "app %s: docker 类型必须指定 image", spec.Name)
		}
	}
	return out, nil
}

// siteDisplayName plan 展示名:name 优先,否则主域名。
func siteDisplayName(spec ManifestSite) string {
	if strings.TrimSpace(spec.Name) != "" {
		return spec.Name
	}
	return spec.Domains[0]
}

// siteDesiredUpstream 期望 upstream:显式 upstream 优先,其次 port 派生;都无返回空(不管理)。
func siteDesiredUpstream(spec ManifestSite) string {
	if spec.Upstream != "" {
		return spec.Upstream
	}
	if spec.Port > 0 {
		return fmt.Sprintf("127.0.0.1:%d", spec.Port)
	}
	return ""
}

func isStaticSiteType(t string) bool {
	return t == model.SiteTypeStatic || t == model.SiteTypePHP
}

// Apply 执行声明式收敛:dryRun 只出 plan;否则按 plan 顺序逐项执行,
// 单项失败不中断其余项,结果逐项报告。plan 阶段发现的硬错误
// (结构非法、类型不可变冲突、创建缺必填)整单 400,不执行任何变更。
func (s *ApplyService) Apply(viewer *Viewer, req ApplyRequest) (*ApplyResponse, error) {
	if viewer == nil || viewer.ID == 0 {
		return nil, Errf(401, "未认证")
	}
	if err := validateManifest(req.Manifest); err != nil {
		return nil, err
	}
	apps, err := s.ownApps(viewer)
	if err != nil {
		return nil, err
	}
	sites, err := s.ownSites(viewer)
	if err != nil {
		return nil, err
	}
	appByName := map[string]*model.App{}
	for i := range apps {
		appByName[apps[i].Name] = &apps[i]
	}
	siteByDomain := map[string]*model.Site{}
	for i := range sites {
		if len(sites[i].Domains) > 0 {
			siteByDomain[sites[i].Domains[0]] = &sites[i]
		}
	}

	var steps []planStep

	// ---- apps ----
	for _, spec := range req.Manifest.Apps {
		existing := appByName[spec.Name]
		if existing == nil {
			createSpec, err := createAppSpec(spec)
			if err != nil {
				return nil, err
			}
			changes := []string{fmt.Sprintf("创建 %s 应用", spec.Type)}
			if spec.Type == model.AppModeLocal {
				changes = append(changes, strChange("command", "", spec.Command), strChange("workdir", "", spec.Workdir))
			} else {
				changes = append(changes, strChange("image", "", spec.Image))
			}
			steps = append(steps, planStep{
				item: PlanItem{Action: "create", Kind: "app", Name: spec.Name, Changes: changes},
				execute: func() ApplyResultItem {
					// local 应用 workdir 相对路径按家目录解析并建目录(清单示例即相对写法),
					// 否则应用建得出却启动不了(工作目录不存在)。
					if createSpec.Mode == model.AppModeLocal && createSpec.Workdir != "" {
						wd := createSpec.Workdir
						if !filepath.IsAbs(wd) {
							wd = filepath.Join(s.Websites.HomeDir(viewer), wd)
						}
						if err := os.MkdirAll(wd, 0o755); err != nil {
							return ApplyResultItem{Action: "create", Kind: "app", Name: spec.Name, Error: fmt.Sprintf("创建工作目录失败: %v", err)}
						}
						if sysGeteuid() == 0 {
							uid := int(PanelUID(viewer.ID))
							_ = os.Lchown(wd, uid, uid)
						}
						createSpec.Workdir = wd
					}
					app, task, err := s.Apps.CreateFor(viewer, createSpec)
					if err != nil {
						return ApplyResultItem{Action: "create", Kind: "app", Name: spec.Name, Error: err.Error()}
					}
					res := ApplyResultItem{Action: "create", Kind: "app", Name: spec.Name, OK: true, ID: app.ID}
					if createSpec.Mode == model.AppModeLocal && createSpec.AutoStart {
						if _, _, serr := s.Apps.Operate(viewer, app, "start"); serr != nil {
							res.Message = fmt.Sprintf("应用已创建但启动失败: %v", serr)
						}
					}
					if task != nil {
						res.TaskID = task.ID
						res.Message = "docker 应用异步安装中,见任务日志"
					}
					return res
				},
			})
			continue
		}
		if existing.Mode != spec.Type {
			return nil, ErrfHint(400, "应用 type 不可变;如需更换请先删除该应用再 apply,或改 manifest 中的 type",
				"app %s: 已有应用类型为 %s,与 manifest 的 %s 不一致", spec.Name, existing.Mode, spec.Type)
		}
		changes, upd := diffApp(spec, existing)
		if len(changes) == 0 {
			steps = append(steps, planStep{item: PlanItem{Action: "noop", Kind: "app", Name: spec.Name, Changes: []string{}}})
			continue
		}
		if existing.Mode == model.AppModeDocker && existing.Status != model.AppStatusStopped {
			changes = append(changes, fmt.Sprintf("警告: docker 应用当前状态 %s,仅停止状态可更新,执行将被拒绝", existing.Status))
		}
		target := *existing
		steps = append(steps, planStep{
			item: PlanItem{Action: "update", Kind: "app", Name: spec.Name, Changes: changes},
			execute: func() ApplyResultItem {
				updated, err := s.Apps.Update(&target, upd)
				if err != nil {
					return ApplyResultItem{Action: "update", Kind: "app", Name: spec.Name, ID: target.ID, Error: err.Error()}
				}
				return ApplyResultItem{Action: "update", Kind: "app", Name: spec.Name, OK: true, ID: updated.ID}
			},
		})
	}

	// ---- sites ----
	// manifest 站点关联的应用 id 集合(prune 时保护,见下)
	protectedAppIDs := map[uint]bool{}
	manifestAppNames := map[string]bool{}
	for _, a := range req.Manifest.Apps {
		manifestAppNames[a.Name] = true
	}
	for _, spec := range req.Manifest.Sites {
		step, err := s.planSite(viewer, spec, siteByDomain[spec.Domains[0]], apps, appByName, protectedAppIDs)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}

	// ---- prune(仅本人资源;先删站点再删应用) ----
	if req.Prune {
		manifestDomains := map[string]bool{}
		for _, st := range req.Manifest.Sites {
			manifestDomains[st.Domains[0]] = true
			// 项目站点关联应用(按主域名命名的约定)受保护,即使未写进 manifest.apps
			if model.IsProjectSiteType(st.Type) {
				if linked := appByName[st.Domains[0]]; linked != nil {
					protectedAppIDs[linked.ID] = true
				}
			}
		}
		for i := range sites {
			site := sites[i]
			if len(site.Domains) == 0 || manifestDomains[site.Domains[0]] {
				continue
			}
			name := site.Domains[0]
			changes := []string{"manifest 未声明,prune 删除站点"}
			if site.RawMode {
				changes = append(changes, "警告: 该站点为手改配置(rawMode),删除将一并移除其 nginx 配置")
			}
			if model.IsProjectSiteType(site.Type) && site.UpstreamAppID != nil {
				if linked := findAppByID(apps, *site.UpstreamAppID); linked != nil && manifestAppNames[linked.Name] {
					if site.Type == model.SiteTypeBinary {
						changes = append(changes, fmt.Sprintf("警告: 关联应用 %s 在 manifest 中声明,但 binary 站点删站会联动卸载它,下次 apply 将重建", linked.Name))
					} else {
						changes = append(changes, fmt.Sprintf("关联应用 %s 在 manifest 中声明,删站前先解绑以免联动卸载", linked.Name))
					}
				} else {
					changes = append(changes, "项目站点删除将联动卸载关联应用")
				}
			}
			target := site
			steps = append(steps, planStep{
				item: PlanItem{Action: "delete", Kind: "site", Name: name, Changes: changes},
				execute: func() ApplyResultItem {
					// 关联应用在 manifest 中声明且非 binary:先解绑,避免删站联动卸载
					if model.IsProjectSiteType(target.Type) && target.Type != model.SiteTypeBinary && target.UpstreamAppID != nil {
						if linked := findAppByID(apps, *target.UpstreamAppID); linked != nil && manifestAppNames[linked.Name] {
							fresh := target
							if _, err := s.Websites.UpdateSite(&fresh, SiteUpdate{
								UpstreamAppID: NullableUint{Set: true, Value: nil},
							}); err != nil {
								return ApplyResultItem{Action: "delete", Kind: "site", Name: name, ID: target.ID,
									Error: fmt.Sprintf("解绑关联应用失败,已中止删站: %v", err)}
							}
						}
					}
					if err := s.Websites.DeleteSite(viewer, target.ID); err != nil {
						return ApplyResultItem{Action: "delete", Kind: "site", Name: name, ID: target.ID, Error: err.Error()}
					}
					return ApplyResultItem{Action: "delete", Kind: "site", Name: name, OK: true, ID: target.ID}
				},
			})
		}
		for i := range apps {
			app := apps[i]
			if manifestAppNames[app.Name] || protectedAppIDs[app.ID] {
				continue
			}
			if app.StoreKey != "" {
				steps = append(steps, planStep{item: PlanItem{
					Action: "noop", Kind: "app", Name: app.Name,
					Changes: []string{fmt.Sprintf("prune 跳过: 商店应用(%s)受保护,不自动删除", app.StoreKey)},
				}})
				continue
			}
			target := app
			steps = append(steps, planStep{
				item: PlanItem{Action: "delete", Kind: "app", Name: app.Name,
					Changes: []string{"manifest 未声明,prune 卸载应用(异步任务,含停进程与清理)"}},
				execute: func() ApplyResultItem {
					if target.Status == model.AppStatusUninstalling {
						return ApplyResultItem{Action: "delete", Kind: "app", Name: target.Name, OK: true, ID: target.ID, Message: "已在卸载中"}
					}
					_, task, err := s.Apps.Operate(viewer, &target, "uninstall")
					if err != nil {
						return ApplyResultItem{Action: "delete", Kind: "app", Name: target.Name, ID: target.ID, Error: err.Error()}
					}
					res := ApplyResultItem{Action: "delete", Kind: "app", Name: target.Name, OK: true, ID: target.ID, Message: "卸载任务已发起"}
					if task != nil {
						res.TaskID = task.ID
					}
					return res
				},
			})
		}
	}

	resp := &ApplyResponse{Plan: []PlanItem{}, Results: []ApplyResultItem{}}
	for _, st := range steps {
		if st.item.Changes == nil {
			st.item.Changes = []string{}
		}
		resp.Plan = append(resp.Plan, st.item)
	}
	if req.DryRun {
		return resp, nil
	}
	resp.Applied = true
	var created, updated, deleted, failed int
	for _, st := range steps {
		var res ApplyResultItem
		if st.execute == nil {
			res = ApplyResultItem{Action: st.item.Action, Kind: st.item.Kind, Name: st.item.Name, OK: true}
		} else {
			res = st.execute()
		}
		resp.Results = append(resp.Results, res)
		switch {
		case !res.OK:
			failed++
		case res.Action == "create":
			created++
		case res.Action == "update":
			updated++
		case res.Action == "delete":
			deleted++
		}
	}
	if s.Audit != nil && created+updated+deleted > 0 {
		s.Audit.Record(viewer, "apply", "manifest", nil, "",
			fmt.Sprintf("prune=%v create=%d update=%d delete=%d failed=%d", req.Prune, created, updated, deleted, failed))
	}
	return resp, nil
}

func findAppByID(apps []model.App, id uint) *model.App {
	for i := range apps {
		if apps[i].ID == id {
			return &apps[i]
		}
	}
	return nil
}

// planSite 为单个清单站点生成计划条目(创建/更新/noop)。
// 项目类型站点同时收敛其关联本地应用(名=主域名,沿用建站编排约定):
// 关联应用的 command/workdir/env 差异并入站点 changes,执行时先应用后站点。
func (s *ApplyService) planSite(viewer *Viewer, spec ManifestSite, existing *model.Site,
	ownApps []model.App, appByName map[string]*model.App, protectedAppIDs map[uint]bool) (planStep, error) {
	name := siteDisplayName(spec)
	domain := spec.Domains[0]
	project := model.IsProjectSiteType(spec.Type)

	if existing == nil {
		// ---- 创建 ----
		httpsMode := spec.HTTPSMode
		if httpsMode == "" {
			httpsMode = model.SiteHTTPSModeHTTP
		}
		if httpsMode == model.SiteHTTPSModeManual {
			return planStep{}, ErrfHint(400, "manual 需证书路径,manifest 未提供;请先以 http/auto 建站再经站点设置上传证书,或改 httpsMode",
				"site %s: 创建时 httpsMode=manual 需要证书与私钥路径", domain)
		}
		site := &model.Site{
			Domains:   append([]string{}, spec.Domains...),
			Type:      spec.Type,
			HTTPSMode: httpsMode,
			Enabled:   true,
		}
		if spec.Remark != nil {
			site.Remark = *spec.Remark
		}
		if spec.Enabled != nil {
			site.Enabled = *spec.Enabled
		}
		changes := []string{fmt.Sprintf("创建 %s 站点 %s", spec.Type, strings.Join(spec.Domains, ","))}
		var linkedSpec *ManifestApp
		switch {
		case isStaticSiteType(spec.Type):
			site.Root = spec.Root // 空=service 兜底 ~/www/<主域名>
			if spec.Root != "" {
				changes = append(changes, strChange("root", "", spec.Root))
			}
		case project && spec.Command != "":
			if spec.Port <= 0 {
				return planStep{}, ErrfHint(400, "项目站点需 port 指定进程监听端口,站点反代 127.0.0.1:<port>",
					"site %s: 指定 command 时必须指定 port", domain)
			}
			workdir := spec.Workdir
			if workdir == "" {
				workdir = filepath.Join(s.Websites.HomeDir(viewer), "apps", siteEntryDirName(domain))
			}
			linkedSpec = &ManifestApp{
				Name: domain, Type: model.AppModeLocal, Command: spec.Command,
				Workdir: workdir, Port: spec.Port, Env: spec.Env,
			}
			autoStart := true
			linkedSpec.AutoStart = &autoStart
			site.Upstream = fmt.Sprintf("127.0.0.1:%d", spec.Port)
			changes = append(changes,
				strChange("upstream", "", site.Upstream),
				fmt.Sprintf("关联应用 %s: command=%q workdir=%q", domain, spec.Command, workdir))
		case spec.Type == model.SiteTypeBinary:
			return planStep{}, ErrfHint(400, "binary 站点需 command 与 port(建站即建本地应用并反代)",
				"site %s: binary 类型必须指定 command 与 port", domain)
		default: // proxy 或无 command 的项目类型:手动反代
			site.Upstream = siteDesiredUpstream(spec)
			if site.Upstream == "" {
				return planStep{}, ErrfHint(400, "proxy 站点需 upstream,或以 port 派生 127.0.0.1:<port>",
					"site %s: 必须指定 upstream 或 port", domain)
			}
			changes = append(changes, strChange("upstream", "", site.Upstream))
		}
		if httpsMode != model.SiteHTTPSModeHTTP {
			changes = append(changes, strChange("httpsMode", "", httpsMode))
		}
		return planStep{
			item: PlanItem{Action: "create", Kind: "site", Name: name, Changes: changes},
			execute: func() ApplyResultItem {
				var linkedApp *model.App
				if linkedSpec != nil {
					createSpec, err := createAppSpec(*linkedSpec)
					if err != nil {
						return ApplyResultItem{Action: "create", Kind: "site", Name: name, Error: err.Error()}
					}
					app, _, err := s.Apps.CreateFor(viewer, createSpec)
					if err != nil {
						return ApplyResultItem{Action: "create", Kind: "site", Name: name, Error: fmt.Sprintf("创建关联应用失败: %v", err)}
					}
					linkedApp = app
					appID := app.ID
					site.UpstreamAppID = &appID
				}
				created, err := s.Websites.CreateSite(viewer, site)
				if err != nil {
					if linkedApp != nil {
						_, _, _ = s.Apps.Operate(viewer, linkedApp, "uninstall") // 回滚,避免孤儿应用
					}
					return ApplyResultItem{Action: "create", Kind: "site", Name: name, Error: err.Error()}
				}
				res := ApplyResultItem{Action: "create", Kind: "site", Name: name, OK: true, ID: created.ID}
				if linkedApp != nil {
					if _, _, serr := s.Apps.Operate(viewer, linkedApp, "start"); serr != nil {
						res.Message = fmt.Sprintf("站点已创建,关联应用启动失败(可稍后手动启动): %v", serr)
					}
				}
				return res
			},
		}, nil
	}

	// ---- 已有站点:比对 ----
	if existing.Type != spec.Type {
		return planStep{}, ErrfHint(400, "站点 type 不可变;如需更换请先删除该站点再 apply,或改 manifest 中的 type",
			"site %s: 已有站点类型为 %s,与 manifest 的 %s 不一致", domain, existing.Type, spec.Type)
	}
	if existing.UpstreamAppID != nil {
		protectedAppIDs[*existing.UpstreamAppID] = true
	}
	var changes []string
	upd := SiteUpdate{}
	if !equalStrings(existing.Domains, spec.Domains) {
		changes = append(changes, fmt.Sprintf("domains: %s -> %s",
			strings.Join(existing.Domains, ","), strings.Join(spec.Domains, ",")))
		domains := append([]string{}, spec.Domains...)
		upd.Domains = &domains
	}
	if spec.HTTPSMode != "" && spec.HTTPSMode != existing.HTTPSMode {
		changes = append(changes, strChange("httpsMode", existing.HTTPSMode, spec.HTTPSMode))
		upd.HTTPSMode = &spec.HTTPSMode
	}
	if spec.Remark != nil && *spec.Remark != existing.Remark {
		changes = append(changes, strChange("remark", existing.Remark, *spec.Remark))
		upd.Remark = spec.Remark
	}
	if spec.Enabled != nil && *spec.Enabled != existing.Enabled {
		changes = append(changes, fmt.Sprintf("enabled: %v -> %v", existing.Enabled, *spec.Enabled))
		upd.Enabled = spec.Enabled
	}
	if isStaticSiteType(spec.Type) {
		if spec.Root != "" && filepath.Clean(spec.Root) != filepath.Clean(existing.Root) {
			changes = append(changes, strChange("root", existing.Root, spec.Root))
			upd.Root = &spec.Root
		}
	} else if desired := siteDesiredUpstream(spec); desired != "" && desired != existing.Upstream {
		changes = append(changes, strChange("upstream", existing.Upstream, desired))
		upd.Upstream = &desired
	}

	// 项目站点关联应用收敛
	var linkedUpdate *struct {
		app *model.App
		upd AppUpdate
	}
	var linkedCreate *ManifestApp
	if project && (spec.Command != "" || spec.Workdir != "" || spec.Env != nil || spec.Port > 0) {
		var linked *model.App
		if existing.UpstreamAppID != nil {
			linked = findAppByID(ownApps, *existing.UpstreamAppID)
		}
		pseudo := ManifestApp{
			Name: domain, Type: model.AppModeLocal, Command: spec.Command,
			Workdir: spec.Workdir, Port: spec.Port, Env: spec.Env,
		}
		if linked == nil {
			if spec.Command == "" {
				changes = append(changes, "警告: 站点无关联应用且 manifest 未给 command,仅收敛站点字段")
			} else {
				if spec.Port <= 0 && siteDesiredUpstream(spec) == "" {
					return planStep{}, ErrfHint(400, "项目站点需 port 指定进程监听端口",
						"site %s: 创建关联应用必须指定 port", domain)
				}
				workdir := spec.Workdir
				if workdir == "" {
					workdir = filepath.Join(s.Websites.HomeDir(viewer), "apps", siteEntryDirName(domain))
				}
				pseudo.Workdir = workdir
				autoStart := true
				pseudo.AutoStart = &autoStart
				linkedCreate = &pseudo
				changes = append(changes, fmt.Sprintf("创建关联应用 %s: command=%q workdir=%q", domain, spec.Command, workdir))
				if upd.Upstream == nil && spec.Port > 0 {
					up := fmt.Sprintf("127.0.0.1:%d", spec.Port)
					if up != existing.Upstream {
						changes = append(changes, strChange("upstream", existing.Upstream, up))
						upd.Upstream = &up
					}
				}
			}
		} else {
			appChanges, appUpd := diffApp(pseudo, linked)
			for _, ch := range appChanges {
				changes = append(changes, "关联应用 "+ch)
			}
			if len(appChanges) > 0 {
				cp := *linked
				linkedUpdate = &struct {
					app *model.App
					upd AppUpdate
				}{app: &cp, upd: appUpd}
			}
		}
	}

	if len(changes) == 0 {
		return planStep{item: PlanItem{Action: "noop", Kind: "site", Name: name, Changes: []string{}}}, nil
	}
	target := *existing
	hasSiteUpdate := upd.Domains != nil || upd.HTTPSMode != nil || upd.Remark != nil ||
		upd.Enabled != nil || upd.Root != nil || upd.Upstream != nil
	return planStep{
		item: PlanItem{Action: "update", Kind: "site", Name: name, Changes: changes},
		execute: func() ApplyResultItem {
			fail := func(err error) ApplyResultItem {
				return ApplyResultItem{Action: "update", Kind: "site", Name: name, ID: target.ID, Error: err.Error()}
			}
			if linkedUpdate != nil {
				if _, err := s.Apps.Update(linkedUpdate.app, linkedUpdate.upd); err != nil {
					return fail(fmt.Errorf("更新关联应用失败: %w", err))
				}
			}
			if linkedCreate != nil {
				createSpec, err := createAppSpec(*linkedCreate)
				if err != nil {
					return fail(err)
				}
				app, _, err := s.Apps.CreateFor(viewer, createSpec)
				if err != nil {
					return fail(fmt.Errorf("创建关联应用失败: %w", err))
				}
				appID := app.ID
				upd.UpstreamAppID = NullableUint{Set: true, Value: &appID}
				hasSiteUpdate = true
				// 启动失败不阻断站点收敛(应用状态由 Start 错误路径落库,可稍后手动启动)
				_, _, _ = s.Apps.Operate(viewer, app, "start")
			}
			if hasSiteUpdate {
				if _, err := s.Websites.UpdateSite(&target, upd); err != nil {
					return fail(err)
				}
			}
			return ApplyResultItem{Action: "update", Kind: "site", Name: name, OK: true, ID: target.ID}
		},
	}, nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

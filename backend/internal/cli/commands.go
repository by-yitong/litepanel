package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// stringList 可重复旗标。
type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// envList --env K=V 可重复。
type envList []string

func (s *envList) String() string { return strings.Join(*s, ",") }
func (s *envList) Set(v string) error {
	if !strings.Contains(v, "=") {
		return fmt.Errorf("--env 须为 K=V 格式: %s", v)
	}
	*s = append(*s, v)
	return nil
}

// envVars 转 API 的 [{name,value}] 形式(站点/应用 env 字段)。
func (s envList) envVars() []map[string]string {
	out := make([]map[string]string, 0, len(s))
	for _, kv := range s {
		k, v, _ := strings.Cut(kv, "=")
		out = append(out, map[string]string{"name": k, "value": v})
	}
	return out
}

// envMap 转 {K:V} 形式(deploy env 字段)。
func (s envList) envMap() map[string]string {
	out := make(map[string]string, len(s))
	for _, kv := range s {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// parseIDArg 解析位置参数 id(正整数)。
func parseIDArg(args []string, usage string) (string, error) {
	if len(args) != 1 {
		return "", usageErr(usage, "需要且仅需要一个 <id> 参数")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n <= 0 {
		return "", usageErr(usage, "id 须为正整数: %s", args[0])
	}
	return args[0], nil
}

// ---------- site ----------

const siteUsage = `用法:
  litepanel site list
  litepanel site create --domain 域名 [--domain 域名2] --type static|php|node|go|python|java|docker|proxy|binary
      [--https-mode http|auto|manual] [--root 目录] [--upstream 地址] [--upstream-app-id N]
      [--command 启动命令] [--work-dir 目录] [--port 端口] [--runtime-id N] [--php-version 8.2]
      [--remark 备注] [--env K=V]... [--body '<JSON>']
  litepanel site update <id> [--domain 域名]... [--listen-port 端口] [--https-port 端口]
      [--remark 备注] [--body '<JSON>']   (domain 可重复,首个为主域名其余为别名,整体替换)
  litepanel site delete <id>
  litepanel site start|stop <id>    (start=enable 启用,stop=disable 停用)`

func (r *runner) cmdSite(args []string) error {
	if len(args) == 0 {
		return usageErr(siteUsage, "缺少 site 子命令")
	}
	switch args[0] {
	case "list":
		data, err := r.client.Do(http.MethodGet, "/sites", nil)
		if err != nil {
			return err
		}
		r.printData(data, tableOf(
			[]string{"ID", "DOMAINS", "TYPE", "HTTPS", "ENABLED", "REMARK"},
			func(it map[string]any) []string {
				return []string{cellStr(it, "id"), cellList(it, "domains"), cellStr(it, "type"),
					cellStr(it, "httpsMode"), cellStr(it, "enabled"), cellStr(it, "remark")}
			}))
		return nil
	case "create":
		return r.siteCreate(args[1:])
	case "update":
		return r.siteUpdate(args[1:])
	case "delete":
		id, err := parseIDArg(args[1:], siteUsage)
		if err != nil {
			return err
		}
		data, err := r.client.Do(http.MethodDelete, "/sites/"+id, nil)
		if err != nil {
			return err
		}
		r.printData(data, nil)
		return nil
	case "start", "enable", "stop", "disable":
		id, err := parseIDArg(args[1:], siteUsage)
		if err != nil {
			return err
		}
		op := "enable"
		if args[0] == "stop" || args[0] == "disable" {
			op = "disable"
		}
		data, err := r.client.Do(http.MethodPost, "/sites/"+id+"/operations", map[string]any{"operation": op})
		if err != nil {
			return err
		}
		r.printData(data, nil)
		return nil
	default:
		return usageErr(siteUsage, "未知 site 子命令: %s", args[0])
	}
}

func (r *runner) siteCreate(args []string) error {
	fs := newFlagSet("site create")
	var domains stringList
	var envs envList
	fs.Var(&domains, "domain", "域名(可重复,首个为主域名)")
	typ := fs.String("type", "", "站点类型")
	httpsMode := fs.String("https-mode", "http", "HTTPS 模式 http|auto|manual")
	root := fs.String("root", "", "根目录")
	upstream := fs.String("upstream", "", "反代上游地址(proxy 类型)")
	upstreamAppID := fs.Int("upstream-app-id", 0, "反代上游应用 id")
	command := fs.String("command", "", "启动命令(项目/binary 类型)")
	workDir := fs.String("work-dir", "", "工作目录(项目/binary 类型)")
	port := fs.Int("port", 0, "监听端口(项目/binary 类型)")
	runtimeID := fs.Int("runtime-id", 0, "运行环境 id(项目类型)")
	phpVersion := fs.String("php-version", "", "PHP 版本(php 类型,如 8.2)")
	remark := fs.String("remark", "", "备注")
	body := fs.String("body", "", "原始 JSON 请求体(与其它旗标互斥,调试用)")
	fs.Var(&envs, "env", "环境变量 K=V(可重复)")
	if err := r.parseFlags(fs, args, siteUsage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	var payload any
	if *body != "" {
		if !json.Valid([]byte(*body)) {
			return usageErr(siteUsage, "--body 不是合法 JSON")
		}
		payload = json.RawMessage(*body)
	} else {
		if len(domains) == 0 || *typ == "" {
			return usageErr(siteUsage, "site create 需要 --domain 与 --type")
		}
		m := map[string]any{
			"domains":   []string(domains),
			"type":      *typ,
			"httpsMode": *httpsMode,
		}
		setIf(m, "remark", *remark)
		setIf(m, "root", *root)
		setIf(m, "upstream", *upstream)
		setIf(m, "command", *command)
		setIf(m, "workDir", *workDir)
		setIf(m, "phpVersion", *phpVersion)
		if *upstreamAppID > 0 {
			m["upstreamAppId"] = *upstreamAppID
		}
		if *port > 0 {
			m["port"] = *port
		}
		if *runtimeID > 0 {
			m["runtimeId"] = *runtimeID
		}
		if len(envs) > 0 {
			m["env"] = envs.envVars()
		}
		payload = m
	}
	data, err := r.client.Do(http.MethodPost, "/sites", payload)
	if err != nil {
		return err
	}
	r.printData(data, nil)
	return nil
}

// siteUpdate 更新站点(部分字段):--domain 整体替换域名列表(首个主域名,其余别名)。
func (r *runner) siteUpdate(args []string) error {
	if len(args) == 0 {
		return usageErr(siteUsage, "site update 需要站点 id")
	}
	id, err := parseIDArg(args[:1], siteUsage)
	if err != nil {
		return err
	}
	fs := newFlagSet("site update")
	var domains stringList
	fs.Var(&domains, "domain", "域名(可重复,首个为主域名其余为别名,整体替换)")
	listenPort := fs.Int("listen-port", -1, "HTTP 监听端口(0=默认 80)")
	httpsPort := fs.Int("https-port", -1, "HTTPS 监听端口(0=默认 443)")
	remark := fs.String("remark", "", "备注")
	body := fs.String("body", "", "原始 JSON 请求体(与其它旗标互斥,调试用)")
	if err := r.parseFlags(fs, args[1:], siteUsage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	var payload any
	if *body != "" {
		if !json.Valid([]byte(*body)) {
			return usageErr(siteUsage, "--body 不是合法 JSON")
		}
		payload = json.RawMessage(*body)
	} else {
		m := map[string]any{}
		if len(domains) > 0 {
			m["domains"] = []string(domains)
		}
		if *listenPort >= 0 {
			m["listenPort"] = *listenPort
		}
		if *httpsPort >= 0 {
			m["httpsPort"] = *httpsPort
		}
		setIf(m, "remark", *remark)
		if len(m) == 0 {
			return usageErr(siteUsage, "site update 至少需要一个更新旗标")
		}
		payload = m
	}
	data, err := r.client.Do(http.MethodPut, "/sites/"+id, payload)
	if err != nil {
		return err
	}
	r.printData(data, nil)
	return nil
}

func setIf(m map[string]any, key, value string) {
	if value != "" {
		m[key] = value
	}
}

// ---------- app ----------

const appUsage = `用法:
  litepanel app list
  litepanel app create --name 名称 --mode docker|local
      [--image 镜像] [--command 命令] [--workdir 目录] [--description 说明]
      [--port 主机端口:容器端口[/udp]]... [--volume 主机路径:容器路径]...
      [--env K=V]... [--auto-start] [--body '<JSON>']
  litepanel app start|stop|restart <id>
  litepanel app logs <id> [--tail N]`

func (r *runner) cmdApp(args []string) error {
	if len(args) == 0 {
		return usageErr(appUsage, "缺少 app 子命令")
	}
	switch args[0] {
	case "list":
		data, err := r.client.Do(http.MethodGet, "/apps", nil)
		if err != nil {
			return err
		}
		r.printData(data, tableOf(
			[]string{"ID", "NAME", "MODE", "STATUS", "IMAGE/COMMAND"},
			func(it map[string]any) []string {
				ic := cellStr(it, "image")
				if ic == "-" {
					ic = cellStr(it, "command")
				}
				return []string{cellStr(it, "id"), cellStr(it, "name"), cellStr(it, "mode"),
					cellStr(it, "status"), ic}
			}))
		return nil
	case "create":
		return r.appCreate(args[1:])
	case "start", "stop", "restart":
		id, err := parseIDArg(args[1:], appUsage)
		if err != nil {
			return err
		}
		data, err := r.client.Do(http.MethodPost, "/apps/"+id+"/operations", map[string]any{"operation": args[0]})
		if err != nil {
			return err
		}
		r.printData(data, nil)
		return nil
	case "logs":
		return r.logsCmd("/apps", args[1:], appUsage)
	default:
		return usageErr(appUsage, "未知 app 子命令: %s", args[0])
	}
}

func (r *runner) appCreate(args []string) error {
	fs := newFlagSet("app create")
	var envs envList
	var ports, volumes stringList
	name := fs.String("name", "", "应用名称")
	mode := fs.String("mode", "", "模式 docker|local")
	image := fs.String("image", "", "Docker 镜像(docker 模式)")
	command := fs.String("command", "", "启动命令")
	workdir := fs.String("workdir", "", "工作目录")
	description := fs.String("description", "", "说明")
	autoStart := fs.Bool("auto-start", false, "开机自启")
	body := fs.String("body", "", "原始 JSON 请求体(调试用)")
	fs.Var(&envs, "env", "环境变量 K=V(可重复)")
	fs.Var(&ports, "port", "端口映射 主机:容器[/udp](可重复)")
	fs.Var(&volumes, "volume", "卷映射 主机路径:容器路径(可重复)")
	if err := r.parseFlags(fs, args, appUsage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	var payload any
	if *body != "" {
		if !json.Valid([]byte(*body)) {
			return usageErr(appUsage, "--body 不是合法 JSON")
		}
		payload = json.RawMessage(*body)
	} else {
		if *name == "" || *mode == "" {
			return usageErr(appUsage, "app create 需要 --name 与 --mode")
		}
		m := map[string]any{"name": *name, "mode": *mode}
		setIf(m, "image", *image)
		setIf(m, "command", *command)
		setIf(m, "workdir", *workdir)
		setIf(m, "description", *description)
		if *autoStart {
			m["autoStart"] = true
		}
		if len(envs) > 0 {
			m["env"] = envs.envVars()
		}
		if len(ports) > 0 {
			parsed, err := parsePortMappings(ports)
			if err != nil {
				return usageErr(appUsage, "%v", err)
			}
			m["ports"] = parsed
		}
		if len(volumes) > 0 {
			parsed := make([]map[string]string, 0, len(volumes))
			for _, v := range volumes {
				host, container, ok := strings.Cut(v, ":")
				if !ok || host == "" || container == "" {
					return usageErr(appUsage, "--volume 须为主机路径:容器路径: %s", v)
				}
				parsed = append(parsed, map[string]string{"host": host, "container": container})
			}
			m["volumes"] = parsed
		}
		payload = m
	}
	data, err := r.client.Do(http.MethodPost, "/apps", payload)
	if err != nil {
		return err
	}
	r.printData(data, nil)
	return nil
}

// parsePortMappings 解析 "8080:80" / "5353:53/udp"。
func parsePortMappings(specs []string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(specs))
	for _, spec := range specs {
		proto := "tcp"
		if i := strings.LastIndex(spec, "/"); i >= 0 {
			proto = spec[i+1:]
			spec = spec[:i]
			if proto != "tcp" && proto != "udp" {
				return nil, fmt.Errorf("--port 协议须为 tcp|udp: %s", spec)
			}
		}
		hostStr, containerStr, ok := strings.Cut(spec, ":")
		host, err1 := strconv.Atoi(hostStr)
		container, err2 := strconv.Atoi(containerStr)
		if !ok || err1 != nil || err2 != nil {
			return nil, fmt.Errorf("--port 须为主机端口:容器端口[/udp]: %s", spec)
		}
		out = append(out, map[string]any{"host": host, "container": container, "protocol": proto})
	}
	return out, nil
}

// logsCmd app/task 日志共用:<id> [--tail N](旗标可在 id 前后)。
func (r *runner) logsCmd(prefix string, args []string, usage string) error {
	fs := newFlagSet("logs")
	tail := fs.Int("tail", 200, "返回尾部行数")
	// flag 包在首个位置参数处停止,故手动把 --tail 抽到前面解析。
	var flagArgs, positional []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--tail" && i+1 < len(args) {
			flagArgs = append(flagArgs, args[i], args[i+1])
			i++
		} else if strings.HasPrefix(args[i], "--tail=") {
			flagArgs = append(flagArgs, args[i])
		} else {
			positional = append(positional, args[i])
		}
	}
	if err := r.parseFlags(fs, flagArgs, usage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	id, err := parseIDArg(positional, usage)
	if err != nil {
		return err
	}
	text, err := r.client.DoText(http.MethodGet, fmt.Sprintf("%s/%s/logs?tail=%d", prefix, id, *tail))
	if err != nil {
		return err
	}
	r.printText(text)
	return nil
}

// ---------- docker / cron / task ----------

const dockerUsage = `用法:
  litepanel docker status
  litepanel docker ps`

func (r *runner) cmdDocker(args []string) error {
	if len(args) == 0 {
		return usageErr(dockerUsage, "缺少 docker 子命令")
	}
	switch args[0] {
	case "status":
		data, err := r.client.Do(http.MethodGet, "/docker/status", nil)
		if err != nil {
			return err
		}
		r.printData(data, func(w io.Writer, data json.RawMessage) bool {
			var st map[string]any
			if json.Unmarshal(data, &st) != nil {
				return false
			}
			fmt.Fprintf(w, "installed: %s\nversion:   %s\ncompose:   %s\n",
				cellStr(st, "installed"), cellStr(st, "version"), cellStr(st, "compose"))
			return true
		})
		return nil
	case "ps":
		data, err := r.client.Do(http.MethodGet, "/containers", nil)
		if err != nil {
			return err
		}
		r.printData(data, tableOf(
			[]string{"ID", "NAME", "IMAGE", "STATE", "STATUS", "PORTS"},
			func(it map[string]any) []string {
				id := cellStr(it, "id")
				if len(id) > 12 {
					id = id[:12]
				}
				return []string{id, cellStr(it, "name"), cellStr(it, "image"),
					cellStr(it, "state"), cellStr(it, "status"), cellStr(it, "ports")}
			}))
		return nil
	default:
		return usageErr(dockerUsage, "未知 docker 子命令: %s", args[0])
	}
}

const cronUsage = `用法:
  litepanel cron list`

func (r *runner) cmdCron(args []string) error {
	if len(args) == 0 || args[0] != "list" {
		return usageErr(cronUsage, "仅支持 cron list")
	}
	data, err := r.client.Do(http.MethodGet, "/crons", nil)
	if err != nil {
		return err
	}
	r.printData(data, tableOf(
		[]string{"ID", "NAME", "SPEC", "TYPE", "ENABLED", "LAST STATUS"},
		func(it map[string]any) []string {
			return []string{cellStr(it, "id"), cellStr(it, "name"), cellStr(it, "spec"),
				cellStr(it, "type"), cellStr(it, "enabled"), cellStr(it, "lastStatus")}
		}))
	return nil
}

const taskUsage = `用法:
  litepanel task get <id>
  litepanel task logs <id> [--tail N]`

func (r *runner) cmdTask(args []string) error {
	if len(args) == 0 {
		return usageErr(taskUsage, "缺少 task 子命令")
	}
	switch args[0] {
	case "get":
		id, err := parseIDArg(args[1:], taskUsage)
		if err != nil {
			return err
		}
		data, err := r.client.Do(http.MethodGet, "/tasks/"+id, nil)
		if err != nil {
			return err
		}
		r.printData(data, nil)
		return nil
	case "logs":
		return r.logsCmd("/tasks", args[1:], taskUsage)
	default:
		return usageErr(taskUsage, "未知 task 子命令: %s", args[0])
	}
}

// ---------- apply / deploy ----------

const applyUsage = `用法:
  litepanel apply -f manifest.yaml [--dry-run] [--prune]
  (-f - 表示从 stdin 读取;清单格式与 POST /apply 的 manifest 一致)`

func (r *runner) cmdApply(args []string) error {
	fs := newFlagSet("apply")
	file := fs.String("f", "", "清单文件(YAML)")
	fileLong := fs.String("file", "", "清单文件(YAML,同 -f)")
	dryRun := fs.Bool("dry-run", false, "只计算差异计划,不执行")
	prune := fs.Bool("prune", false, "删除清单外受管资源")
	if err := r.parseFlags(fs, args, applyUsage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	path := *file
	if path == "" {
		path = *fileLong
	}
	if path == "" {
		return usageErr(applyUsage, "apply 需要 -f <manifest.yaml>")
	}
	var raw []byte
	var err error
	if path == "-" {
		raw, err = io.ReadAll(r.stdin)
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return fmt.Errorf("读取清单失败: %w", err)
	}
	manifest, err := parseManifestYAML(raw)
	if err != nil {
		return err
	}
	data, err := r.client.Do(http.MethodPost, "/apply", map[string]any{
		"manifest": manifest,
		"dryRun":   *dryRun,
		"prune":    *prune,
	})
	if err != nil {
		return err
	}
	r.printData(data, nil)
	return nil
}

// parseManifestYAML 把 YAML 清单转 JSON 对象(与 POST /apply 的 manifest 一致)。
func parseManifestYAML(raw []byte) (json.RawMessage, error) {
	jsonRaw, err := yaml.YAMLToJSON(raw)
	if err != nil {
		return nil, fmt.Errorf("清单 YAML 解析失败: %w", err)
	}
	var obj map[string]any
	if json.Unmarshal(jsonRaw, &obj) != nil || obj == nil {
		return nil, fmt.Errorf("清单须为 YAML 对象(顶层键值对)")
	}
	return json.RawMessage(jsonRaw), nil
}

const deployUsage = `用法:
  litepanel deploy --name 名称 --source git|dir|binary
      [--url Git地址] [--ref 分支/tag] [--path 本地路径]
      [--runtime go|node|python|java|php|binary|static]
      [--domain 域名] [--port 端口] [--https-mode http|auto]
      [--command 启动命令] [--workdir 工作目录] [--env K=V]...
  返回 {taskId},用 litepanel task get|logs <id> 跟进。
  注:deploy 的 --url 是 Git 地址;面板地址用环境变量或写在 deploy 之前的 --url。`

func (r *runner) cmdDeploy(args []string) error {
	fs := newFlagSet("deploy")
	var envs envList
	name := fs.String("name", "", "应用/站点名称")
	source := fs.String("source", "", "来源 git|dir|binary")
	url := fs.String("url", "", "Git 仓库地址(source=git)")
	ref := fs.String("ref", "", "Git 分支/tag/commit(source=git)")
	path := fs.String("path", "", "本地路径(source=dir|binary)")
	runtime := fs.String("runtime", "", "运行时 go|node|python|java|php|binary|static")
	domain := fs.String("domain", "", "绑定域名")
	port := fs.Int("port", 0, "监听端口")
	httpsMode := fs.String("https-mode", "", "HTTPS 模式 http|auto")
	command := fs.String("command", "", "显式启动命令(优先于 runtime 推导)")
	workdir := fs.String("workdir", "", "工作目录")
	fs.Var(&envs, "env", "环境变量 K=V(可重复)")
	if err := r.parseFlags(fs, args, deployUsage); err != nil {
		if err == errHelpShown {
			return nil
		}
		return err
	}
	payload, err := buildDeployPayload(deployParams{
		Name: *name, Source: *source, URL: *url, Path: *path, Ref: *ref,
		Runtime: *runtime, Domain: *domain, Port: *port, HTTPSMode: *httpsMode,
		Command: *command, Workdir: *workdir, Env: envs.envMap(),
	})
	if err != nil {
		return usageErr(deployUsage, "%v", err)
	}
	data, err := r.client.Do(http.MethodPost, "/deploy", payload)
	if err != nil {
		return err
	}
	r.printData(data, nil)
	return nil
}

// deployParams deploy 参数(CLI 旗标与 MCP 工具参数的共同形状)。
type deployParams struct {
	Name, Source, URL, Path, Ref string
	Runtime, Domain, HTTPSMode   string
	Command, Workdir             string
	Port                         int
	Env                          map[string]string
}

// buildDeployPayload 组装 POST /deploy 请求体(CLI 与 MCP 共用)。
// 真实契约(service.DeployRequest):source 为对象 {kind,url,path,ref}。
func buildDeployPayload(p deployParams) (map[string]any, error) {
	if p.Name == "" {
		return nil, fmt.Errorf("deploy 需要 name")
	}
	source := map[string]any{"kind": p.Source}
	switch p.Source {
	case "git":
		if p.URL == "" {
			return nil, fmt.Errorf("source=git 需要 url")
		}
		source["url"] = p.URL
		setIf(source, "ref", p.Ref)
	case "dir", "binary":
		if p.Path == "" {
			return nil, fmt.Errorf("source=%s 需要 path", p.Source)
		}
		source["path"] = p.Path
	default:
		return nil, fmt.Errorf("source 须为 git|dir|binary: %q", p.Source)
	}
	m := map[string]any{"name": p.Name, "source": source}
	setIf(m, "runtime", p.Runtime)
	setIf(m, "domain", p.Domain)
	setIf(m, "httpsMode", p.HTTPSMode)
	setIf(m, "command", p.Command)
	setIf(m, "workdir", p.Workdir)
	if p.Port > 0 {
		m["port"] = p.Port
	}
	if len(p.Env) > 0 {
		m["env"] = p.Env
	}
	return m, nil
}

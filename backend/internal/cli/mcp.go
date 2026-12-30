package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"litepanel/internal/agentcore"
	"litepanel/internal/config"
)

// MCP(stdio)服务:JSON-RPC 2.0,逐行消息(newline-delimited)。
// 实现 initialize(协议版本协商)/ping/tools/list/tools/call,
// 以及 resources/list、prompts/list 空列表(兼容探活的客户端)。
// 工具调用一律转调面板 HTTP API,请求头 X-LitePanel-Source: mcp。

// supportedProtocolVersions 服务端支持的 MCP 协议版本(新→旧)。
var supportedProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type mcpServer struct {
	client *Client
	cfgErr error // 连接配置错误:工具调用时以 isError 返回
	out    io.Writer
}

// ServeMCP 运行 MCP stdio 服务,直到 stdin EOF。返回退出码。
func ServeMCP(client *Client, cfgErr error, stdin io.Reader, stdout, stderr io.Writer) int {
	s := &mcpServer{client: client, cfgErr: cfgErr, out: stdout}
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	enc := json.NewEncoder(stdout)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		for _, resp := range s.handleRaw([]byte(line)) {
			if err := enc.Encode(resp); err != nil {
				fmt.Fprintln(stderr, "mcp: 写响应失败:", err)
				return 1
			}
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(stderr, "mcp: 读 stdin 失败:", err)
		return 1
	}
	return 0
}

// rpcRequest JSON-RPC 请求;ID 缺失(nil)= 通知,不回响应。
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// handleRaw 处理一行输入(单请求或批量数组),返回待写出的响应列表。
func (s *mcpServer) handleRaw(raw []byte) []rpcResponse {
	if len(raw) > 0 && raw[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(raw, &batch); err != nil {
			return []rpcResponse{errorResponse(nil, -32700, "Parse error", nil)}
		}
		var out []rpcResponse
		for _, item := range batch {
			out = append(out, s.handleRaw(item)...)
		}
		return out
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return []rpcResponse{errorResponse(nil, -32700, "Parse error", nil)}
	}
	if req.Method == "" {
		if req.ID == nil {
			return nil
		}
		return []rpcResponse{errorResponse(req.ID, -32600, "Invalid Request: 缺少 method", nil)}
	}
	isNotification := req.ID == nil
	result, rpcErr := s.dispatch(req.Method, req.Params)
	if isNotification {
		return nil
	}
	if rpcErr != nil {
		return []rpcResponse{{JSONRPC: "2.0", ID: req.ID, Error: rpcErr}}
	}
	return []rpcResponse{{JSONRPC: "2.0", ID: req.ID, Result: result}}
}

func errorResponse(id json.RawMessage, code int, message string, data any) rpcResponse {
	if id == nil {
		id = json.RawMessage("null")
	}
	return rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: message, Data: data}}
}

func (s *mcpServer) dispatch(method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params), nil
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil
	case "tools/call":
		return s.handleToolsCall(params)
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found: " + method}
	}
}

func (s *mcpServer) handleInitialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := supportedProtocolVersions[0]
	for _, v := range supportedProtocolVersions {
		if p.ProtocolVersion == v {
			version = v
			break
		}
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{
			"name":    "litepanel",
			"version": config.Version,
		},
		"instructions": "LitePanel 服务器管理面板的 MCP 接口:站点/应用/Docker/计划任务的查询与操作," +
			"以及声明式 apply 与一键 deploy。所有操作经面板 HTTP API 执行,权限与 API token 所属用户一致。" +
			"破坏性操作(site_delete、apply prune)执行前应先向用户确认;apply 可先 dryRun=true 看计划。" +
			"agent_* 为内置 server-agent(读写文件/跑命令/后台任务,等同 root,仅管理员 token 可用,操作落审计)。",
	}
}

// ---------- 工具定义 ----------

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func prop(typ, desc string) map[string]any {
	return map[string]any{"type": typ, "description": desc}
}

func idProp(what string) map[string]any {
	return prop("integer", what+" id(正整数,可从对应 list 工具查到)。例: 3")
}

func toolDefinitions() []toolDef {
	siteBody := map[string]any{
		"type": "object",
		"description": "站点字段:domains(域名数组,必填)、type(static|php|node|go|python|java|docker|proxy|binary,必填)、" +
			"httpsMode(http|auto|manual,必填)、remark、root(静态根目录)、upstream(proxy 上游地址)、upstreamAppId、" +
			"command/workDir/port(项目与 binary 类型)、runtimeId、phpVersion(php 类型)、env([{name,value}])。" +
			"例: {\"domains\":[\"example.com\"],\"type\":\"static\",\"httpsMode\":\"http\"}",
	}
	appBody := map[string]any{
		"type": "object",
		"description": "应用字段:name(必填)、mode(docker|local,必填)、image(docker 模式镜像)、command、workdir、" +
			"description、ports([{host,container,protocol}])、volumes([{host,container}])、env([{name,value}])、autoStart。" +
			"例: {\"name\":\"my-api\",\"mode\":\"docker\",\"image\":\"nginx:latest\",\"ports\":[{\"host\":8080,\"container\":80,\"protocol\":\"tcp\"}]}",
	}
	tools := []toolDef{
		{Name: "site_list", Description: "列出全部站点(id、域名、类型、HTTPS 模式、启用状态)。",
			InputSchema: schema(map[string]any{})},
		{Name: "site_get", Description: "按 id 查单个站点详情。",
			InputSchema: schema(map[string]any{"id": idProp("站点")}, "id")},
		{Name: "site_create", Description: "创建站点。项目类型(node/go/python/java/binary)需 command/workDir/port;proxy 需 upstream 或 upstreamAppId。",
			InputSchema: schema(map[string]any{"site": siteBody}, "site")},
		{Name: "site_update", Description: "更新站点(部分字段,nil/缺失=不修改;type 不可改)。",
			InputSchema: schema(map[string]any{"id": idProp("站点"), "site": siteBody}, "id", "site")},
		{Name: "site_delete", Description: "删除站点(破坏性,执行前向用户确认)。",
			InputSchema: schema(map[string]any{"id": idProp("站点")}, "id")},
		{Name: "site_operate", Description: "启用/停用站点。operation: enable|disable(兼容 start|stop)。",
			InputSchema: schema(map[string]any{
				"id":        idProp("站点"),
				"operation": prop("string", "enable|disable。例: \"disable\""),
			}, "id", "operation")},
		{Name: "app_list", Description: "列出全部应用(id、名称、模式 docker/local、状态、镜像/命令)。",
			InputSchema: schema(map[string]any{})},
		{Name: "app_get", Description: "按 id 查单个应用详情。",
			InputSchema: schema(map[string]any{"id": idProp("应用")}, "id")},
		{Name: "app_create", Description: "创建应用(docker 模式跑容器,local 模式跑本地进程)。",
			InputSchema: schema(map[string]any{"app": appBody}, "app")},
		{Name: "app_operate", Description: "启停/重启/卸载应用。operation: start|stop|restart|uninstall(uninstall 为异步任务,破坏性)。",
			InputSchema: schema(map[string]any{
				"id":        idProp("应用"),
				"operation": prop("string", "start|stop|restart|uninstall。例: \"restart\""),
			}, "id", "operation")},
		{Name: "app_logs", Description: "取应用日志尾部若干行(纯文本)。",
			InputSchema: schema(map[string]any{
				"id":   idProp("应用"),
				"tail": prop("integer", "尾部行数,默认 200。例: 100"),
			}, "id")},
		{Name: "docker_status", Description: "Docker 可用性:是否安装、版本、是否支持 compose。",
			InputSchema: schema(map[string]any{})},
		{Name: "docker_containers", Description: "列出 Docker 容器(id、名称、镜像、状态、端口)。",
			InputSchema: schema(map[string]any{})},
		{Name: "cron_list", Description: "列出计划任务(id、名称、cron 表达式、类型、启用状态、上次结果)。",
			InputSchema: schema(map[string]any{})},
		{Name: "apply", Description: "声明式清单应用(幂等):按 manifest 期望状态对齐站点/应用等资源,返回执行计划与结果。" +
			"建议先 dryRun=true 看计划再正式执行;prune=true 会删除清单外受管资源(破坏性,先确认)。",
			InputSchema: schema(map[string]any{
				"manifest": map[string]any{"type": "object",
					"description": "期望状态清单对象 {apps:[...],sites:[...]}(与 POST /apply 的 manifest 一致;app: name/type(local|docker)/command/workdir/port/env/autoStart/image;site: domains/type/upstream/root/httpsMode/command/workdir/port/env/remark/enabled)。例: {\"sites\":[{\"domains\":[\"example.com\"],\"type\":\"static\",\"httpsMode\":\"http\"}]}"},
				"dryRun": prop("boolean", "true=只计算差异计划不执行,默认 false"),
				"prune":  prop("boolean", "true=删除清单外受管资源,默认 false"),
			}, "manifest")},
		{Name: "deploy", Description: "一键部署:从 Git 仓库/本地目录/二进制部署应用并可绑定域名,返回 {taskId};用 task_get/task_logs 跟进进度。",
			InputSchema: schema(map[string]any{
				"name":      prop("string", "应用/站点名称。例: \"my-api\""),
				"source":    prop("string", "来源:git|dir|binary"),
				"url":       prop("string", "Git 仓库地址(source=git 必填)。例: \"https://github.com/user/repo.git\""),
				"path":      prop("string", "服务器本地路径(source=dir|binary 必填,家目录内)。例: \"apps/my-api\""),
				"ref":       prop("string", "Git 分支/tag/commit(source=git 可选)"),
				"runtime":   prop("string", "运行时:go|node|python|java|php|binary|static(可空,由服务端探测)"),
				"domain":    prop("string", "绑定域名(可空)。例: \"api.example.com\""),
				"port":      prop("integer", "应用监听端口(static/php 可省,其余必填)。例: 8080"),
				"httpsMode": prop("string", "HTTPS 模式:http|auto(可空=http)"),
				"command":   prop("string", "显式启动命令(可选,优先于 runtime 推导)"),
				"workdir":   prop("string", "工作目录(可选,家目录内)"),
				"env": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"},
					"description": "环境变量键值对。例: {\"NODE_ENV\":\"production\"}"},
			}, "name", "source")},
		{Name: "task_get", Description: "查异步任务详情(apply/deploy/uninstall 等返回的 taskId)。",
			InputSchema: schema(map[string]any{"id": idProp("任务")}, "id")},
		{Name: "task_logs", Description: "取异步任务日志尾部若干行(纯文本)。",
			InputSchema: schema(map[string]any{
				"id":   idProp("任务"),
				"tail": prop("integer", "尾部行数,默认 200"),
			}, "id")},
	}
	// 内置 server-agent 工具(agent_ 前缀,转调 POST /agent/tools/<name>,仅管理员)。
	for _, t := range agentcore.New(agentcore.Config{}).Tools() {
		tools = append(tools, toolDef{
			Name:        "agent_" + t.Name,
			Description: "[server-agent] " + t.Description,
			InputSchema: t.InputSchema,
		})
	}
	return tools
}

// ---------- 工具调用 ----------

func (s *mcpServer) handleToolsCall(params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: -32602, Message: "Invalid params: 需要 name 与 arguments"}
	}
	if s.cfgErr != nil {
		return toolErrorResult(&APIError{Code: 0, Message: "连接配置错误: " + s.cfgErr.Error(),
			Hint: "检查 ~/.config/litepanel/config.json,或设置 LITEPANEL_URL/LITEPANEL_TOKEN"}), nil
	}
	data, err := s.callTool(p.Name, p.Arguments)
	if err != nil {
		var unknown *unknownToolError
		if errors.As(err, &unknown) {
			return nil, &rpcError{Code: -32602, Message: unknown.Error()}
		}
		var invalid *invalidArgsError
		if errors.As(err, &invalid) {
			return nil, &rpcError{Code: -32602, Message: invalid.Error()}
		}
		return toolErrorResult(err), nil
	}
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(data)}},
		"isError": false,
	}, nil
}

// toolErrorResult 工具执行错误:isError=true,文本为 {code,message,hint} JSON。
func toolErrorResult(err error) any {
	payload := map[string]any{"code": 1, "message": err.Error()}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		payload["code"] = apiErr.Code
		payload["message"] = apiErr.Message
		if apiErr.Hint != "" {
			payload["hint"] = apiErr.Hint
		}
	}
	raw, _ := json.Marshal(payload)
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(raw)}},
		"isError": true,
	}
}

type unknownToolError struct{ name string }

func (e *unknownToolError) Error() string { return "Unknown tool: " + e.name }

type invalidArgsError struct{ msg string }

func (e *invalidArgsError) Error() string { return "Invalid arguments: " + e.msg }

// 参数取值辅助。
func argID(args map[string]json.RawMessage) (string, error) {
	raw, ok := args["id"]
	if !ok {
		return "", &invalidArgsError{"缺少必填参数 id"}
	}
	var n int
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		return strconv.Itoa(n), nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if v, err := strconv.Atoi(s); err == nil && v > 0 {
			return s, nil
		}
	}
	return "", &invalidArgsError{"id 须为正整数"}
}

func argString(args map[string]json.RawMessage, key string, required bool) (string, error) {
	raw, ok := args[key]
	if !ok {
		if required {
			return "", &invalidArgsError{"缺少必填参数 " + key}
		}
		return "", nil
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", &invalidArgsError{key + " 须为字符串"}
	}
	if required && s == "" {
		return "", &invalidArgsError{key + " 不能为空"}
	}
	return s, nil
}

func argBool(args map[string]json.RawMessage, key string) bool {
	var b bool
	if raw, ok := args[key]; ok {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func argInt(args map[string]json.RawMessage, key string, def int) int {
	var n int
	if raw, ok := args[key]; ok && json.Unmarshal(raw, &n) == nil && n > 0 {
		return n
	}
	return def
}

// argObject 取必填对象参数,原样透传(字段校验交给面板 API)。
func argObject(args map[string]json.RawMessage, key string) (json.RawMessage, error) {
	raw, ok := args[key]
	if !ok || len(raw) == 0 {
		return nil, &invalidArgsError{"缺少必填参数 " + key}
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || obj == nil {
		return nil, &invalidArgsError{key + " 须为 JSON 对象"}
	}
	return raw, nil
}

// callTool 工具名 → API 调用,返回 data 原始 JSON(日志类包装为 {id,logs})。
func (s *mcpServer) callTool(name string, args map[string]json.RawMessage) (json.RawMessage, error) {
	c := s.client
	if strings.HasPrefix(name, "agent_") {
		body := map[string]json.RawMessage{}
		for k, v := range args {
			body[k] = v
		}
		return c.Do(http.MethodPost, "/agent/tools/"+strings.TrimPrefix(name, "agent_"), body)
	}
	switch name {
	case "site_list":
		return c.Do(http.MethodGet, "/sites", nil)
	case "site_get":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodGet, "/sites/"+id, nil)
	case "site_create":
		body, err := argObject(args, "site")
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodPost, "/sites", body)
	case "site_update":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		body, err := argObject(args, "site")
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodPut, "/sites/"+id, body)
	case "site_delete":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodDelete, "/sites/"+id, nil)
	case "site_operate":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		op, err := argString(args, "operation", true)
		if err != nil {
			return nil, err
		}
		switch op {
		case "start":
			op = "enable"
		case "stop":
			op = "disable"
		case "enable", "disable":
		default:
			return nil, &invalidArgsError{"operation 须为 enable|disable"}
		}
		return c.Do(http.MethodPost, "/sites/"+id+"/operations", map[string]any{"operation": op})
	case "app_list":
		return c.Do(http.MethodGet, "/apps", nil)
	case "app_get":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodGet, "/apps/"+id, nil)
	case "app_create":
		body, err := argObject(args, "app")
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodPost, "/apps", body)
	case "app_operate":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		op, err := argString(args, "operation", true)
		if err != nil {
			return nil, err
		}
		switch op {
		case "start", "stop", "restart", "uninstall":
		default:
			return nil, &invalidArgsError{"operation 须为 start|stop|restart|uninstall"}
		}
		return c.Do(http.MethodPost, "/apps/"+id+"/operations", map[string]any{"operation": op})
	case "app_logs":
		return s.logsResult("/apps", args)
	case "docker_status":
		return c.Do(http.MethodGet, "/docker/status", nil)
	case "docker_containers":
		return c.Do(http.MethodGet, "/containers", nil)
	case "cron_list":
		return c.Do(http.MethodGet, "/crons", nil)
	case "apply":
		manifest, err := argObject(args, "manifest")
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodPost, "/apply", map[string]any{
			"manifest": manifest,
			"dryRun":   argBool(args, "dryRun"),
			"prune":    argBool(args, "prune"),
		})
	case "deploy":
		name, err := argString(args, "name", true)
		if err != nil {
			return nil, err
		}
		source, err := argString(args, "source", true)
		if err != nil {
			return nil, err
		}
		url, _ := argString(args, "url", false)
		path, _ := argString(args, "path", false)
		ref, _ := argString(args, "ref", false)
		runtime, _ := argString(args, "runtime", false)
		domain, _ := argString(args, "domain", false)
		httpsMode, _ := argString(args, "httpsMode", false)
		command, _ := argString(args, "command", false)
		workdir, _ := argString(args, "workdir", false)
		var env map[string]string
		if raw, ok := args["env"]; ok {
			if json.Unmarshal(raw, &env) != nil {
				return nil, &invalidArgsError{"env 须为字符串键值对象"}
			}
		}
		payload, err := buildDeployPayload(deployParams{
			Name: name, Source: source, URL: url, Path: path, Ref: ref,
			Runtime: runtime, Domain: domain, HTTPSMode: httpsMode,
			Command: command, Workdir: workdir, Port: argInt(args, "port", 0), Env: env,
		})
		if err != nil {
			return nil, &invalidArgsError{err.Error()}
		}
		return c.Do(http.MethodPost, "/deploy", payload)
	case "task_get":
		id, err := argID(args)
		if err != nil {
			return nil, err
		}
		return c.Do(http.MethodGet, "/tasks/"+id, nil)
	case "task_logs":
		return s.logsResult("/tasks", args)
	default:
		return nil, &unknownToolError{name}
	}
}

func (s *mcpServer) logsResult(prefix string, args map[string]json.RawMessage) (json.RawMessage, error) {
	id, err := argID(args)
	if err != nil {
		return nil, err
	}
	tail := argInt(args, "tail", 200)
	text, err := s.client.DoText(http.MethodGet, fmt.Sprintf("%s/%s/logs?tail=%d", prefix, id, tail))
	if err != nil {
		return nil, err
	}
	idNum, _ := strconv.Atoi(id)
	raw, _ := json.Marshal(map[string]any{"id": idNum, "logs": text})
	return raw, nil
}

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"litepanel/internal/config"
)

// 全局选项(可出现在命令任意位置,由 extractGlobals 先行抽取)。
type globalOptions struct {
	JSON  bool
	URL   string
	Token string
}

// valueFlags 取值的旗标名(抽全局旗标时跳过其值,避免把值误认成 --json 等)。
var valueFlags = map[string]bool{
	"--url": true, "--token": true, "--domain": true, "--type": true,
	"--https-mode": true, "--root": true, "--upstream": true,
	"--upstream-app-id": true, "--command": true, "--work-dir": true,
	"--workdir": true, "--port": true, "--remark": true, "--runtime-id": true,
	"--php-version": true, "--body": true, "--name": true, "--mode": true,
	"--image": true, "--description": true, "--env": true, "--volume": true,
	"-f": true, "--file": true, "--source": true, "--path": true,
	"--runtime": true, "--tail": true, "--ref": true,
}

// extractGlobals 从参数中抽出 --json/--url/--token,返回剩余参数。
// 例外:deploy 子命令自己的 --url(Git 地址)不抽——deploy 之后的 --url 归 deploy,
// 面板地址须写在 deploy 之前(如 litepanel --url http://面板 deploy --url git地址)。
func extractGlobals(args []string) (globalOptions, []string, error) {
	var g globalOptions
	var rest []string
	seenDeploy := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		isGlobalURL := a == "--url" && !seenDeploy
		isGlobalURLEq := strings.HasPrefix(a, "--url=") && !seenDeploy
		switch {
		case a == "--json":
			g.JSON = true
		case isGlobalURL || a == "--token":
			if i+1 >= len(args) {
				return g, nil, fmt.Errorf("旗标 %s 缺少值", a)
			}
			i++
			if a == "--url" {
				g.URL = args[i]
			} else {
				g.Token = args[i]
			}
		case isGlobalURLEq:
			g.URL = strings.TrimPrefix(a, "--url=")
		case strings.HasPrefix(a, "--token="):
			g.Token = strings.TrimPrefix(a, "--token=")
		default:
			if len(rest) == 0 && a == "deploy" {
				seenDeploy = true
			}
			rest = append(rest, a)
			// 取值旗标的值原样保留,不参与全局抽取。
			name := a
			if eq := strings.Index(a, "="); eq >= 0 {
				name = a[:eq]
			}
			if valueFlags[name] && !strings.Contains(a, "=") && i+1 < len(args) {
				i++
				rest = append(rest, args[i])
			}
		}
	}
	return g, rest, nil
}

// runner 一次 CLI 执行的上下文。
type runner struct {
	out    io.Writer
	errOut io.Writer
	stdin  io.Reader
	global globalOptions
	client *Client
}

// Run CLI 入口:args 为 os.Args[1:](非空)。返回进程退出码:
// 0 成功,1 API/运行错误,2 用法错误。
func Run(args []string, stdout, stderr io.Writer) int {
	return runWithStdin(args, os.Stdin, stdout, stderr)
}

func runWithStdin(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	global, rest, err := extractGlobals(args)
	if err != nil {
		fmt.Fprintln(stderr, "错误:", err)
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprint(stdout, usageText)
		return 0
	}
	cmd, cmdArgs := rest[0], rest[1:]
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "litepanel v%s\n", config.Version)
		return 0
	}

	cfg, err := LoadConnConfig(global.URL, global.Token)
	r := &runner{out: stdout, errOut: stderr, stdin: stdin, global: global}
	if cmd == "mcp" {
		// MCP:配置错误不退出,留到工具调用时以 isError 返回,让 AI 客户端能看到原因。
		var cfgErr error
		if err != nil {
			cfgErr = err
		}
		return ServeMCP(NewClient(cfg, "mcp"), cfgErr, stdin, stdout, stderr)
	}
	if err != nil {
		return r.fail(err)
	}
	r.client = NewClient(cfg, "cli")

	switch cmd {
	case "site":
		err = r.cmdSite(cmdArgs)
	case "app":
		err = r.cmdApp(cmdArgs)
	case "docker":
		err = r.cmdDocker(cmdArgs)
	case "cron":
		err = r.cmdCron(cmdArgs)
	case "apply":
		err = r.cmdApply(cmdArgs)
	case "deploy":
		err = r.cmdDeploy(cmdArgs)
	case "task":
		err = r.cmdTask(cmdArgs)
	default:
		fmt.Fprintf(stderr, "未知命令: %s\n\n%s", cmd, usageText)
		return 2
	}
	if err != nil {
		var ue *usageError
		if errors.As(err, &ue) {
			fmt.Fprintln(stderr, "错误:", ue.msg)
			if ue.usage != "" {
				fmt.Fprintln(stderr, ue.usage)
			}
			return 2
		}
		return r.fail(err)
	}
	return 0
}

// fail 输出错误(--json 时机器可读 JSON 到 stderr)并返回退出码 1。
func (r *runner) fail(err error) int {
	var apiErr *APIError
	if r.global.JSON {
		payload := map[string]any{"code": 1, "message": err.Error()}
		if errors.As(err, &apiErr) {
			payload["code"] = apiErr.Code
			payload["message"] = apiErr.Message
			if apiErr.Hint != "" {
				payload["hint"] = apiErr.Hint
			}
		}
		raw, _ := json.Marshal(payload)
		fmt.Fprintln(r.errOut, string(raw))
		return 1
	}
	fmt.Fprintln(r.errOut, "错误:", err)
	return 1
}

// usageError 用法错误(退出码 2)。
type usageError struct {
	msg   string
	usage string
}

func (e *usageError) Error() string { return e.msg }

func usageErr(usage, format string, args ...any) error {
	return &usageError{msg: fmt.Sprintf(format, args...), usage: usage}
}

// newFlagSet 建子命令旗标集(错误不自动打印,由调用方统一处理)。
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parseFlags 解析旗标;--help/-h 时打印用法并返回 errHelpShown。
var errHelpShown = errors.New("help shown")

func (r *runner) parseFlags(fs *flag.FlagSet, args []string, usage string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(r.out, usage)
			return errHelpShown
		}
		return usageErr(usage, "%v", err)
	}
	return nil
}

// printData 输出 data:--json 或无表格渲染函数时打印美化 JSON,否则表格。
func (r *runner) printData(data json.RawMessage, table func(w io.Writer, data json.RawMessage) bool) {
	if !r.global.JSON && table != nil && table(r.out, data) {
		return
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, data, "", "  ") == nil {
		fmt.Fprintln(r.out, pretty.String())
		return
	}
	fmt.Fprintln(r.out, string(data))
}

// printText 输出纯文本(日志);--json 时包装为 {"logs": ...}。
func (r *runner) printText(text string) {
	if r.global.JSON {
		raw, _ := json.Marshal(map[string]string{"logs": text})
		fmt.Fprintln(r.out, string(raw))
		return
	}
	fmt.Fprint(r.out, text)
	if text != "" && !strings.HasSuffix(text, "\n") {
		fmt.Fprintln(r.out)
	}
}

// listItems 从列表 data 中取条目数组:兼容裸数组与 {items,total}。
func listItems(data json.RawMessage) ([]map[string]any, bool) {
	var arr []map[string]any
	if json.Unmarshal(data, &arr) == nil {
		return arr, true
	}
	var wrapped struct {
		Items []map[string]any `json:"items"`
	}
	if json.Unmarshal(data, &wrapped) == nil && wrapped.Items != nil {
		return wrapped.Items, true
	}
	return nil, false
}

// tableOf 按列定义渲染列表表格;data 不是列表时返回 false(回退 JSON)。
func tableOf(headers []string, cell func(item map[string]any) []string) func(io.Writer, json.RawMessage) bool {
	return func(w io.Writer, data json.RawMessage) bool {
		items, ok := listItems(data)
		if !ok {
			return false
		}
		tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
		fmt.Fprintln(tw, strings.Join(headers, "\t"))
		for _, item := range items {
			fmt.Fprintln(tw, strings.Join(cell(item), "\t"))
		}
		tw.Flush()
		return true
	}
}

// 单元格取值辅助(缺失/类型不符返回 "-")。
func cellStr(item map[string]any, key string) string {
	v, ok := item[key]
	if !ok || v == nil {
		return "-"
	}
	switch t := v.(type) {
	case string:
		if t == "" {
			return "-"
		}
		return t
	case float64:
		return fmt.Sprintf("%v", int64(t))
	case bool:
		if t {
			return "yes"
		}
		return "no"
	default:
		return fmt.Sprintf("%v", t)
	}
}

func cellList(item map[string]any, key string) string {
	v, ok := item[key].([]any)
	if !ok || len(v) == 0 {
		return "-"
	}
	parts := make([]string, 0, len(v))
	for _, e := range v {
		parts = append(parts, fmt.Sprintf("%v", e))
	}
	return strings.Join(parts, ",")
}

const usageText = `LitePanel 命令行(同一二进制;无子命令时启动面板服务)

用法:
  litepanel <命令> [参数] [--json] [--url 地址] [--token 令牌]

命令:
  site list                          站点列表
  site create --domain 域名 --type 类型 [选项]   创建站点
  site update <id> [--domain 域名]... [--listen-port 端口]  更新站点(域名首个主域名其余别名)
  site delete <id>                   删除站点
  site start|stop <id>               启用/停用站点(enable/disable)
  app list                           应用列表
  app create --name 名称 --mode 模式 [选项]      创建应用
  app start|stop|restart <id>        启停/重启应用
  app logs <id> [--tail N]           应用日志
  docker status                      Docker 状态
  docker ps                          容器列表
  cron list                          计划任务列表
  apply -f manifest.yaml [--dry-run] [--prune]   声明式清单应用
  deploy --name 名称 --source git|dir|binary [选项]  一键部署
  task get <id>                      异步任务详情
  task logs <id> [--tail N]          异步任务日志
  mcp                                以 MCP stdio 服务运行(供 AI 客户端接入)
  help                               本帮助
  version                            版本

全局旗标(任意位置):
  --json          机器可读 JSON 输出(错误也输出 JSON 到 stderr)
  --url 地址      面板地址(默认 http://127.0.0.1:8899)
  --token 令牌    API token(Bearer)

连接配置优先级:--url/--token > 环境变量 LITEPANEL_URL/LITEPANEL_TOKEN
  > ~/.config/litepanel/config.json({"url": "...", "token": "..."}) > 默认值
`

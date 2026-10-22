package service

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 防火墙模式。
const (
	FirewallModeUfw      = "ufw"
	FirewallModeIptables = "iptables"
	FirewallModeNone     = "none"
)

const (
	firewallIptablesWarning = "iptables 模式规则不持久化,重启后失效,建议安装 ufw"
	firewallNoneWarning     = "未检测到 ufw 或 iptables"
	firewallInstallHint     = "未检测到 ufw 或 iptables,请先安装 ufw 或 iptables"
	// firewallDeleteLoopMax iptables 删规则循环上限(清掉重复插入,防御无限循环)。
	firewallDeleteLoopMax = 100
)

// fwExecFn 命令执行抽象:合并 stdout/stderr,便于测试注入假实现。
type fwExecFn func(ctx context.Context, name string, args ...string) (stdout string, err error)

// firewallExecCommand 生产实现:exec.CommandContext,10s 超时,输出合并。
func firewallExecCommand(ctx context.Context, name string, args ...string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, name, args...).CombinedOutput()
	return string(out), err
}

// FirewallRule 归一化后的防火墙规则(ufw / iptables 两种模式同构)。
type FirewallRule struct {
	Index   int    `json:"index"`  // ufw:编号;iptables:-S 输出中的序号(1 起)
	Port    int    `json:"port"`   // 无法解析为单一端口时为 0
	Proto   string `json:"proto"`  // tcp / udp,无法确定时为空
	Action  string `json:"action"` // allow / deny / other
	From    string `json:"from"`   // ufw 默认 Anywhere,iptables 默认 0.0.0.0/0
	Comment string `json:"comment"`
	Spec    string `json:"spec"` // 原始规则行(去首尾空白)
}

// FirewallRuleSpec 添加/删除规则的请求规格。
type FirewallRuleSpec struct {
	Action  string `json:"action"`            // allow / deny
	Port    int    `json:"port"`              // 1-65535
	Proto   string `json:"proto"`             // tcp / udp
	Comment string `json:"comment,omitempty"` // 仅添加时可选,ufw 支持
}

// FirewallStatus 防火墙状态。
type FirewallStatus struct {
	Mode    string         `json:"mode"` // ufw / iptables / none
	Enabled bool           `json:"enabled"`
	Rules   []FirewallRule `json:"rules"`
	Warning string         `json:"warning,omitempty"`
}

// FirewallService 防火墙管理:ufw 优先,iptables 兜底(无持久化)。
type FirewallService struct {
	execFn     fwExecFn
	lookPathFn func(name string) (string, error)
}

// NewFirewallService 构造防火墙服务(生产实现)。
func NewFirewallService() *FirewallService {
	return &FirewallService{
		execFn:     firewallExecCommand,
		lookPathFn: exec.LookPath,
	}
}

// detectMode 探测可用模式:有 ufw → ufw;有 iptables → iptables;都无 → none。
func (s *FirewallService) detectMode() string {
	if _, err := s.lookPathFn("ufw"); err == nil {
		return FirewallModeUfw
	}
	if _, err := s.lookPathFn("iptables"); err == nil {
		return FirewallModeIptables
	}
	return FirewallModeNone
}

// Status 查询防火墙状态与规则列表。
func (s *FirewallService) Status(ctx context.Context) (*FirewallStatus, error) {
	switch s.detectMode() {
	case FirewallModeUfw:
		out, err := s.execFn(ctx, "ufw", "status", "numbered")
		if err != nil {
			// 降级返回告警而非 500(面板通常以 root 运行;非 root 时仍可打开页面)
			return &FirewallStatus{Mode: FirewallModeUfw, Enabled: false, Rules: []FirewallRule{}, Warning: "读取 ufw 状态失败: " + firewallErrText(out, err)}, nil
		}
		enabled, rules := firewallParseUfwStatus(out)
		return &FirewallStatus{Mode: FirewallModeUfw, Enabled: enabled, Rules: rules}, nil
	case FirewallModeIptables:
		out, err := s.execFn(ctx, "iptables", "-S", "INPUT")
		if err != nil {
			return &FirewallStatus{Mode: FirewallModeIptables, Enabled: false, Rules: []FirewallRule{}, Warning: "读取 iptables 规则失败(通常需要 root 权限): " + firewallErrText(out, err)}, nil
		}
		return &FirewallStatus{
			Mode:    FirewallModeIptables,
			Enabled: true,
			Rules:   firewallParseIptablesRules(out),
			Warning: firewallIptablesWarning,
		}, nil
	default:
		return &FirewallStatus{
			Mode:    FirewallModeNone,
			Enabled: false,
			Rules:   []FirewallRule{},
			Warning: firewallNoneWarning,
		}, nil
	}
}

// SetEnabled 启用/停用防火墙(仅 ufw 支持;iptables 恒启用)。
func (s *FirewallService) SetEnabled(ctx context.Context, enabled bool) error {
	switch s.detectMode() {
	case FirewallModeUfw:
		verb := "enable"
		if !enabled {
			verb = "disable"
		}
		if out, err := s.execFn(ctx, "ufw", "--force", verb); err != nil {
			return Errf(500, "执行 ufw 失败: %s", firewallErrText(out, err))
		}
		return nil
	case FirewallModeIptables:
		return Errf(400, "iptables 模式无需启停")
	default:
		return Errf(400, firewallInstallHint)
	}
}

// AddRule 添加端口规则。
func (s *FirewallService) AddRule(ctx context.Context, spec FirewallRuleSpec) error {
	if err := firewallValidateRuleSpec(spec); err != nil {
		return err
	}
	switch s.detectMode() {
	case FirewallModeUfw:
		args := []string{spec.Action, firewallPortProto(spec)}
		if spec.Comment != "" {
			args = append(args, "comment", spec.Comment)
		}
		if out, err := s.execFn(ctx, "ufw", args...); err != nil {
			return Errf(500, "执行 ufw 失败: %s", firewallErrText(out, err))
		}
		return nil
	case FirewallModeIptables:
		target := "ACCEPT"
		if spec.Action == "deny" {
			target = "DROP"
		}
		out, err := s.execFn(ctx, "iptables", "-I", "INPUT", "1", "-p", spec.Proto, "--dport", strconv.Itoa(spec.Port), "-j", target)
		if err != nil {
			return Errf(500, "执行 iptables 失败: %s", firewallErrText(out, err))
		}
		return nil
	default:
		return Errf(400, firewallInstallHint)
	}
}

// DeleteRule 按规格删除端口规则。
func (s *FirewallService) DeleteRule(ctx context.Context, spec FirewallRuleSpec) error {
	if err := firewallValidateRuleSpec(spec); err != nil {
		return err
	}
	switch s.detectMode() {
	case FirewallModeUfw:
		// ufw --force delete 按规格删除(v4/v6 一起删)。
		out, err := s.execFn(ctx, "ufw", "--force", "delete", spec.Action, firewallPortProto(spec))
		if err != nil {
			return Errf(400, "删除失败,规则可能不存在: %s", firewallErrText(out, err))
		}
		return nil
	case FirewallModeIptables:
		// 循环 -D 直到无匹配,清掉重复插入的规则。
		target := "ACCEPT"
		if spec.Action == "deny" {
			target = "DROP"
		}
		deleted := 0
		for i := 0; i < firewallDeleteLoopMax; i++ {
			_, err := s.execFn(ctx, "iptables", "-D", "INPUT", "-p", spec.Proto, "--dport", strconv.Itoa(spec.Port), "-j", target)
			if err != nil {
				break
			}
			deleted++
		}
		if deleted == 0 {
			return Errf(400, "删除失败,规则不存在")
		}
		return nil
	default:
		return Errf(400, firewallInstallHint)
	}
}

// firewallPortProto 拼 "<port>/<proto>"。
func firewallPortProto(spec FirewallRuleSpec) string {
	return strconv.Itoa(spec.Port) + "/" + spec.Proto
}

// firewallValidateRuleSpec 校验规则规格,非法返回 400。
func firewallValidateRuleSpec(spec FirewallRuleSpec) error {
	if spec.Action != "allow" && spec.Action != "deny" {
		return Errf(400, "action 仅支持 allow/deny")
	}
	if spec.Proto != "tcp" && spec.Proto != "udp" {
		return Errf(400, "proto 仅支持 tcp/udp")
	}
	if spec.Port < 1 || spec.Port > 65535 {
		return Errf(400, "端口非法,须为 1-65535")
	}
	return nil
}

// firewallErrText 拼接命令错误文本(输出 + exit 错误)。
func firewallErrText(out string, err error) string {
	msg := strings.TrimSpace(out)
	if msg == "" {
		return err.Error()
	}
	return msg + " (" + err.Error() + ")"
}

// firewallUfwRuleRe 匹配 ufw status numbered 的规则行,如 "[ 1] 22/tcp  ALLOW IN  Anywhere"。
var firewallUfwRuleRe = regexp.MustCompile(`^\[\s*(\d+)\]\s+(.*)$`)

// firewallParseUfwStatus 解析 `ufw status numbered` 输出:启用状态 + 规则列表。
func firewallParseUfwStatus(out string) (bool, []FirewallRule) {
	enabled := false
	rules := []FirewallRule{}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "Status:") {
			enabled = strings.TrimSpace(strings.TrimPrefix(line, "Status:")) == "active"
			continue
		}
		if r, ok := firewallParseUfwRuleLine(line); ok {
			rules = append(rules, r)
		}
	}
	return enabled, rules
}

// firewallParseUfwRuleLine 解析单条 ufw 编号规则行;过滤 "(v6)" 重复行。
func firewallParseUfwRuleLine(line string) (FirewallRule, bool) {
	m := firewallUfwRuleRe.FindStringSubmatch(line)
	if m == nil {
		return FirewallRule{}, false
	}
	body := m[2]
	if strings.Contains(body, "(v6)") {
		return FirewallRule{}, false
	}
	idx, err := strconv.Atoi(m[1])
	if err != nil {
		return FirewallRule{}, false
	}
	r := FirewallRule{Index: idx, From: "Anywhere", Spec: line}
	if i := strings.Index(body, "#"); i >= 0 {
		r.Comment = strings.TrimSpace(body[i+1:])
		body = strings.TrimSpace(body[:i])
	}
	fields := strings.Fields(body)
	if len(fields) < 2 {
		return FirewallRule{}, false
	}
	r.Action = strings.ToLower(fields[1])
	rest := fields[2:]
	if len(rest) > 0 {
		switch rest[0] { // 方向词 IN/OUT/FWD 不属于 from
		case "IN", "OUT", "FWD":
			rest = rest[1:]
		}
	}
	if len(rest) > 0 {
		r.From = strings.Join(rest, " ")
	}
	to := fields[0]
	if i := strings.Index(to, "/"); i >= 0 {
		r.Proto = to[i+1:]
		to = to[:i]
	}
	if p, err := strconv.Atoi(to); err == nil {
		r.Port = p
	} else {
		r.Port, r.Proto = 0, ""
	}
	return r, true
}

// firewallParseIptablesRules 解析 `iptables -S INPUT` 输出。
// 可解析为 {proto, 单一端口, ACCEPT/DROP} 的行归一化;其余行 spec 原样保留、action 置 other。
func firewallParseIptablesRules(out string) []FirewallRule {
	rules := []FirewallRule{}
	idx := 0
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if !strings.HasPrefix(line, "-A ") {
			continue // 跳过空行与 -P 策略行
		}
		idx++
		r := FirewallRule{Index: idx, From: "0.0.0.0/0", Spec: line}
		var proto, dport, target string
		tokens := strings.Fields(line)
		for i := 0; i < len(tokens); i++ {
			switch tokens[i] {
			case "-p", "--protocol":
				if i+1 < len(tokens) {
					proto = tokens[i+1]
					i++
				}
			case "--dport", "--dports", "--sport":
				if i+1 < len(tokens) {
					dport = tokens[i+1]
					i++
				}
			case "-j", "--jump":
				if i+1 < len(tokens) {
					target = tokens[i+1]
					i++
				}
			}
		}
		if target == "ACCEPT" || target == "DROP" {
			r.Action = map[string]string{"ACCEPT": "allow", "DROP": "deny"}[target]
			if (proto == "tcp" || proto == "udp") && dport != "" {
				if p, err := strconv.Atoi(dport); err == nil && p >= 1 && p <= 65535 {
					r.Port, r.Proto = p, proto
					rules = append(rules, r)
					continue
				}
			}
		}
		r.Action = "other"
		rules = append(rules, r)
	}
	return rules
}

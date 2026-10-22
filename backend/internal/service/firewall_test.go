package service

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

// firewallCallRecord 记录一次假执行的命令名与参数。
type firewallCallRecord struct {
	name string
	args []string
}

// firewallExecRecorder 构造假 fwExecFn:记录调用并按序返回结果。
// results 为空时每次都返回 {out, err};否则第 n 次调用返回 results[n-1](越界取最后一个)。
func firewallExecRecorder(out string, err error, calls *[]firewallCallRecord) fwExecFn {
	return func(ctx context.Context, name string, args ...string) (string, error) {
		if calls != nil {
			*calls = append(*calls, firewallCallRecord{name: name, args: append([]string(nil), args...)})
		}
		return out, err
	}
}

// firewallTestService 按模式构造可注入服务:mode ∈ ufw/iptables/none。
func firewallTestService(mode string, execFn fwExecFn) *FirewallService {
	return &FirewallService{
		execFn: execFn,
		lookPathFn: func(name string) (string, error) {
			if (mode == FirewallModeUfw && name == "ufw") || (mode == FirewallModeIptables && name == "iptables") {
				return "/usr/sbin/" + name, nil
			}
			return "", exec.ErrNotFound
		},
	}
}

const firewallUfwNumberedSample = `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere
[ 2] 8080/tcp                   ALLOW IN    Anywhere                  (v6)
[ 3] 443                        DENY IN     Anywhere
[ 4] 3306/tcp                   ALLOW IN    192.168.1.0/24            # mysql LAN
[ 5] 22/tcp (v6)                ALLOW IN    Anywhere (v6)
`

// TestFirewallParseUfwNumbered ufw status numbered 解析:active 判定、v6 行过滤、注释与 from 解析。
func TestFirewallParseUfwNumbered(t *testing.T) {
	enabled, rules := firewallParseUfwStatus(firewallUfwNumberedSample)
	if !enabled {
		t.Fatal("enabled 应为 true(Status: active)")
	}
	if len(rules) != 3 {
		t.Fatalf("规则数不符(应过滤两条 v6 行): got %d, rules=%+v", len(rules), rules)
	}
	want0 := FirewallRule{Index: 1, Port: 22, Proto: "tcp", Action: "allow", From: "Anywhere",
		Spec: "[ 1] 22/tcp                     ALLOW IN    Anywhere"}
	if rules[0] != want0 {
		t.Fatalf("rules[0] 不符:\n got %+v\nwant %+v", rules[0], want0)
	}
	if rules[1].Action != "deny" || rules[1].Port != 443 || rules[1].Proto != "" {
		t.Fatalf("rules[1](无 proto 的 443)解析不符: %+v", rules[1])
	}
	if rules[2].Comment != "mysql LAN" || rules[2].From != "192.168.1.0/24" || rules[2].Port != 3306 || rules[2].Proto != "tcp" {
		t.Fatalf("rules[2](注释 + 指定来源)解析不符: %+v", rules[2])
	}
}

// TestFirewallParseUfwInactive inactive 时 enabled=false 且无规则。
func TestFirewallParseUfwInactive(t *testing.T) {
	enabled, rules := firewallParseUfwStatus("Status: inactive\n")
	if enabled {
		t.Fatal("enabled 应为 false(Status: inactive)")
	}
	if len(rules) != 0 {
		t.Fatalf("inactive 不应有规则: %+v", rules)
	}
}

const firewallIptablesSaveSample = `-P INPUT ACCEPT
-A INPUT -i lo -j ACCEPT
-A INPUT -p tcp -m tcp --dport 22 -j ACCEPT
-A INPUT -p tcp -m tcp --dport 22 -j ACCEPT
-A INPUT -p udp -m udp --dport 53 -j DROP
-A INPUT -p tcp -m tcp --dport 1000:2000 -j ACCEPT
`

// TestFirewallParseIptablesSave iptables -S INPUT 解析:归一化 + 不可解析行 action=other。
func TestFirewallParseIptablesSave(t *testing.T) {
	rules := firewallParseIptablesRules(firewallIptablesSaveSample)
	if len(rules) != 5 {
		t.Fatalf("规则数不符(-P 行应跳过): got %d, rules=%+v", len(rules), rules)
	}
	// idx 1: -i lo 无端口 → other
	if rules[0].Action != "other" || rules[0].Port != 0 || rules[0].Spec != "-A INPUT -i lo -j ACCEPT" {
		t.Fatalf("lo 行应为 other 且 spec 保留: %+v", rules[0])
	}
	// idx 2/3: 22/tcp allow(重复插入保留两行)
	for _, r := range rules[1:3] {
		if r.Port != 22 || r.Proto != "tcp" || r.Action != "allow" || r.From != "0.0.0.0/0" {
			t.Fatalf("22/tcp 行解析不符: %+v", r)
		}
	}
	// idx 4: 53/udp deny
	if rules[3].Port != 53 || rules[3].Proto != "udp" || rules[3].Action != "deny" {
		t.Fatalf("53/udp 行解析不符: %+v", rules[3])
	}
	// idx 5: 端口段 1000:2000 无法归一 → other
	if rules[4].Action != "other" || rules[4].Port != 0 {
		t.Fatalf("端口段行应为 other: %+v", rules[4])
	}
	// 序号为 -A 行顺序(1 起)
	for i, r := range rules {
		if r.Index != i+1 {
			t.Fatalf("index 应为 -A 行序号: got %+v want %d", r.Index, i+1)
		}
	}
}

// TestFirewallUfwCommandBuild ufw 模式命令构造断言(注入假 fwExecFn)。
func TestFirewallUfwCommandBuild(t *testing.T) {
	ctx := context.Background()

	t.Run("add with comment", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("", nil, &calls))
		if err := svc.AddRule(ctx, FirewallRuleSpec{Action: "allow", Port: 22, Proto: "tcp", Comment: "SSH"}); err != nil {
			t.Fatalf("AddRule 报错: %v", err)
		}
		want := []firewallCallRecord{{name: "ufw", args: []string{"allow", "22/tcp", "comment", "SSH"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("命令不符:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("add deny without comment", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("", nil, &calls))
		if err := svc.AddRule(ctx, FirewallRuleSpec{Action: "deny", Port: 53, Proto: "udp"}); err != nil {
			t.Fatalf("AddRule 报错: %v", err)
		}
		want := []firewallCallRecord{{name: "ufw", args: []string{"deny", "53/udp"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("无 comment 应省略 comment 段:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("", nil, &calls))
		if err := svc.DeleteRule(ctx, FirewallRuleSpec{Action: "allow", Port: 22, Proto: "tcp"}); err != nil {
			t.Fatalf("DeleteRule 报错: %v", err)
		}
		want := []firewallCallRecord{{name: "ufw", args: []string{"--force", "delete", "allow", "22/tcp"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("命令不符:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("delete nonexistent", func(t *testing.T) {
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("Could not delete non-existent rule\n", errors.New("exit status 1"), nil))
		err := svc.DeleteRule(ctx, FirewallRuleSpec{Action: "allow", Port: 9999, Proto: "tcp"})
		if err == nil || !strings.Contains(err.Error(), "规则可能不存在") {
			t.Fatalf("删除不存在规则应报错: %v", err)
		}
	})

	t.Run("enable disable", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("", nil, &calls))
		if err := svc.SetEnabled(ctx, true); err != nil {
			t.Fatalf("SetEnabled(true) 报错: %v", err)
		}
		if err := svc.SetEnabled(ctx, false); err != nil {
			t.Fatalf("SetEnabled(false) 报错: %v", err)
		}
		want := []firewallCallRecord{
			{name: "ufw", args: []string{"--force", "enable"}},
			{name: "ufw", args: []string{"--force", "disable"}},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("命令不符:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("status parses numbered output", func(t *testing.T) {
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder(firewallUfwNumberedSample, nil, nil))
		st, err := svc.Status(ctx)
		if err != nil {
			t.Fatalf("Status 报错: %v", err)
		}
		if st.Mode != FirewallModeUfw || !st.Enabled || len(st.Rules) != 3 {
			t.Fatalf("ufw 状态不符: %+v", st)
		}
	})
}

// TestFirewallIptablesMode iptables 模式:恒启用 + warning、命令构造、循环删除。
func TestFirewallIptablesMode(t *testing.T) {
	ctx := context.Background()

	t.Run("status always enabled with warning", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeIptables, firewallExecRecorder(firewallIptablesSaveSample, nil, &calls))
		st, err := svc.Status(ctx)
		if err != nil {
			t.Fatalf("Status 报错: %v", err)
		}
		if st.Mode != FirewallModeIptables || !st.Enabled || st.Warning != firewallIptablesWarning {
			t.Fatalf("iptables 状态不符: %+v", st)
		}
		if len(st.Rules) != 5 {
			t.Fatalf("规则解析不符: %+v", st.Rules)
		}
		want := []firewallCallRecord{{name: "iptables", args: []string{"-S", "INPUT"}}}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("命令不符:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("enable returns 400", func(t *testing.T) {
		svc := firewallTestService(FirewallModeIptables, firewallExecRecorder("", nil, nil))
		err := svc.SetEnabled(ctx, true)
		he, ok := err.(*HTTPError)
		if !ok || he.Code != 400 || he.Msg != "iptables 模式无需启停" {
			t.Fatalf("iptables 启停应 400「iptables 模式无需启停」: %v", err)
		}
	})

	t.Run("add rule", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeIptables, firewallExecRecorder("", nil, &calls))
		if err := svc.AddRule(ctx, FirewallRuleSpec{Action: "allow", Port: 8080, Proto: "tcp"}); err != nil {
			t.Fatalf("AddRule 报错: %v", err)
		}
		if err := svc.AddRule(ctx, FirewallRuleSpec{Action: "deny", Port: 53, Proto: "udp"}); err != nil {
			t.Fatalf("AddRule 报错: %v", err)
		}
		want := []firewallCallRecord{
			{name: "iptables", args: []string{"-I", "INPUT", "1", "-p", "tcp", "--dport", "8080", "-j", "ACCEPT"}},
			{name: "iptables", args: []string{"-I", "INPUT", "1", "-p", "udp", "--dport", "53", "-j", "DROP"}},
		}
		if !reflect.DeepEqual(calls, want) {
			t.Fatalf("命令不符:\n got %+v\nwant %+v", calls, want)
		}
	})

	t.Run("delete loops until no match", func(t *testing.T) {
		var calls []firewallCallRecord
		svc := firewallTestService(FirewallModeIptables, firewallDeleteSeqRecorder(&calls))
		if err := svc.DeleteRule(ctx, FirewallRuleSpec{Action: "allow", Port: 22, Proto: "tcp"}); err != nil {
			t.Fatalf("DeleteRule 报错: %v", err)
		}
		if len(calls) != 3 { // 两次成功删除重复规则 + 一次无匹配
			t.Fatalf("应循环删到无匹配(3 次调用): got %d", len(calls))
		}
		wantArgs := []string{"-D", "INPUT", "-p", "tcp", "--dport", "22", "-j", "ACCEPT"}
		for i, c := range calls {
			if c.name != "iptables" || !reflect.DeepEqual(c.args, wantArgs) {
				t.Fatalf("第 %d 次删除命令不符: %+v", i+1, c)
			}
		}
	})

	t.Run("delete nonexistent returns 400", func(t *testing.T) {
		svc := firewallTestService(FirewallModeIptables, firewallExecRecorder("iptables: Bad rule (does a matching rule exist in that chain?).", errors.New("exit status 1"), nil))
		err := svc.DeleteRule(ctx, FirewallRuleSpec{Action: "allow", Port: 9999, Proto: "tcp"})
		he, ok := err.(*HTTPError)
		if !ok || he.Code != 400 {
			t.Fatalf("删除不存在规则应 400: %v", err)
		}
	})
}

// firewallDeleteSeqRecorder 前 2 次成功、之后失败(模拟两条重复规则被清光)。
func firewallDeleteSeqRecorder(calls *[]firewallCallRecord) fwExecFn {
	n := 0
	return func(ctx context.Context, name string, args ...string) (string, error) {
		n++
		if calls != nil {
			*calls = append(*calls, firewallCallRecord{name: name, args: append([]string(nil), args...)})
		}
		if n <= 2 {
			return "", nil
		}
		return "iptables: Bad rule (does a matching rule exist in that chain?).", errors.New("exit status 1")
	}
}

// TestFirewallNoneMode 无 ufw/iptables:none 状态 + 写接口 400 且不执行命令。
func TestFirewallNoneMode(t *testing.T) {
	ctx := context.Background()
	svc := firewallTestService(FirewallModeNone, func(ctx context.Context, name string, args ...string) (string, error) {
		t.Errorf("none 模式不应执行命令: %s %v", name, args)
		return "", errors.New("unexpected exec")
	})

	st, err := svc.Status(ctx)
	if err != nil {
		t.Fatalf("Status 报错: %v", err)
	}
	want := &FirewallStatus{Mode: FirewallModeNone, Enabled: false, Rules: []FirewallRule{}, Warning: firewallNoneWarning}
	if !reflect.DeepEqual(st, want) {
		t.Fatalf("none 状态不符:\n got %+v\nwant %+v", st, want)
	}

	for name, fn := range map[string]func() error{
		"SetEnabled": func() error { return svc.SetEnabled(ctx, true) },
		"AddRule":    func() error { return svc.AddRule(ctx, FirewallRuleSpec{Action: "allow", Port: 22, Proto: "tcp"}) },
		"DeleteRule": func() error { return svc.DeleteRule(ctx, FirewallRuleSpec{Action: "allow", Port: 22, Proto: "tcp"}) },
	} {
		err := fn()
		he, ok := err.(*HTTPError)
		if !ok || he.Code != 400 {
			t.Fatalf("%s 应返回 400 提示安装: %v", name, err)
		}
	}
}

// TestFirewallValidateRuleSpec 非法规格(action/proto/port)统一 400。
func TestFirewallValidateRuleSpec(t *testing.T) {
	cases := []FirewallRuleSpec{
		{Action: "reject", Port: 22, Proto: "tcp"},   // action 非法
		{Action: "allow", Port: 22, Proto: "icmp"},   // proto 非法
		{Action: "allow", Port: 0, Proto: "tcp"},     // 端口下越界
		{Action: "allow", Port: 65536, Proto: "tcp"}, // 端口上越界
		{Action: "allow", Port: -1, Proto: "udp"},    // 负端口
		{Action: "", Port: 22, Proto: ""},            // 全空
	}
	for _, spec := range cases {
		err := firewallValidateRuleSpec(spec)
		he, ok := err.(*HTTPError)
		if !ok || he.Code != 400 {
			t.Fatalf("规格 %+v 应 400: %v", spec, err)
		}
		// 校验应发生在模式探测/执行之前(含 none 模式也先报参数错误)
		svc := firewallTestService(FirewallModeUfw, firewallExecRecorder("", nil, nil))
		if err := svc.AddRule(context.Background(), spec); !ok || err == nil {
			t.Fatalf("AddRule 应拒绝 %+v: %v", spec, err)
		}
	}
	if err := firewallValidateRuleSpec(FirewallRuleSpec{Action: "deny", Port: 1, Proto: "udp"}); err != nil {
		t.Fatalf("合法规格不应报错: %v", err)
	}
}

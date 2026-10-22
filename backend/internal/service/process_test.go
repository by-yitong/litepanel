package service

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

// processKillCall 记录一次假 killFn 收到的 pid 与信号。
type processKillCall struct {
	pid int
	sig syscall.Signal
}

// processKillStub 构造记录型假 killFn(可按序返回错误;results 为空时恒返回 nil)。
func processKillStub(calls *[]processKillCall, results ...error) func(pid int, sig syscall.Signal) error {
	return func(pid int, sig syscall.Signal) error {
		*calls = append(*calls, processKillCall{pid: pid, sig: sig})
		if len(results) == 0 {
			return nil
		}
		r := results[len(*calls)-1]
		if r == nil {
			return nil
		}
		return r
	}
}

// processTestService 固定 selfPid=4242 的可注入服务。
func processTestService(killFn func(pid int, sig syscall.Signal) error) *ProcessService {
	return newProcessServiceWith(killFn, func() int { return 4242 })
}

// processErrCode 取 HTTPError 的 code,err 非 HTTPError 时失败。
func processErrCode(t *testing.T, err error) int {
	t.Helper()
	var he *HTTPError
	if !errors.As(err, &he) {
		t.Fatalf("错误应为 *HTTPError,got %T: %v", err, err)
	}
	return he.Code
}

// TestProcessKillSignalMap signal 映射:term→SIGTERM、kill→SIGKILL、缺省/空串→SIGTERM、非法值→400。
func TestProcessKillSignalMap(t *testing.T) {
	cases := []struct {
		name   string
		signal string
		want   syscall.Signal
		wantOK bool
	}{
		{name: "term", signal: "term", want: syscall.SIGTERM, wantOK: true},
		{name: "kill", signal: "kill", want: syscall.SIGKILL, wantOK: true},
		{name: "缺省空串", signal: "", want: syscall.SIGTERM, wantOK: true},
		{name: "非法值", signal: "hup", wantOK: false},
		{name: "大小写敏感", signal: "TERM", wantOK: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []processKillCall
			svc := processTestService(processKillStub(&calls))
			err := svc.Kill(12345, tc.signal)
			if !tc.wantOK {
				if err == nil {
					t.Fatal("非法 signal 应返回错误")
				}
				if code := processErrCode(t, err); code != 400 {
					t.Fatalf("非法 signal 错误码应为 400,got %d(%v)", code, err)
				}
				if len(calls) != 0 {
					t.Fatalf("非法 signal 不应触发 killFn,calls=%v", calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("合法 signal 不应出错: %v", err)
			}
			if len(calls) != 1 || calls[0].pid != 12345 || calls[0].sig != tc.want {
				t.Fatalf("killFn 调用不符: want pid=12345 sig=%v, got %+v", tc.want, calls)
			}
		})
	}
}

// TestProcessKillGuards pid 守卫:pid<=1 与面板自身 pid 均 400 且不触发 killFn。
func TestProcessKillGuards(t *testing.T) {
	for _, pid := range []int{0, 1, -100} {
		var calls []processKillCall
		svc := processTestService(processKillStub(&calls))
		err := svc.Kill(pid, "term")
		if err == nil {
			t.Fatalf("pid=%d 应被守卫拒绝", pid)
		}
		if code := processErrCode(t, err); code != 400 {
			t.Fatalf("pid=%d 错误码应为 400,got %d", pid, code)
		}
		if msg := err.Error(); !strings.Contains(msg, "init") {
			t.Fatalf("pid=%d 应提示拒绝结束 init 进程,got %q", pid, msg)
		}
		if len(calls) != 0 {
			t.Fatalf("pid=%d 不应触发 killFn,calls=%v", pid, calls)
		}
	}
	var calls []processKillCall
	svc := processTestService(processKillStub(&calls))
	err := svc.Kill(4242, "kill")
	if err == nil {
		t.Fatal("面板自身 pid 应被守卫拒绝")
	}
	if code := processErrCode(t, err); code != 400 {
		t.Fatalf("自身 pid 错误码应为 400,got %d", code)
	}
	if msg := err.Error(); !strings.Contains(msg, "面板自身") {
		t.Fatalf("自身 pid 应提示拒绝结束面板自身进程,got %q", msg)
	}
	if len(calls) != 0 {
		t.Fatalf("自身 pid 不应触发 killFn,calls=%v", calls)
	}
}

// TestProcessKillErrnoMap killFn 错误映射:ESRCH→404、EPERM→403、其他→500、成功→nil。
func TestProcessKillErrnoMap(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		wantMsg string
	}{
		{name: "ESRCH", err: syscall.ESRCH, wantMsg: "进程不存在"},
		{name: "EPERM", err: syscall.EPERM, wantMsg: "无权限结束该进程"},
		{name: "其他错误", err: errors.New("boom"), wantMsg: "结束进程失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var calls []processKillCall
			svc := processTestService(processKillStub(&calls, tc.err))
			err := svc.Kill(999, "term")
			if err == nil {
				t.Fatal("killFn 出错时 Kill 应返回错误")
			}
			wantCode := map[string]int{"ESRCH": 404, "EPERM": 403, "其他错误": 500}[tc.name]
			if code := processErrCode(t, err); code != wantCode {
				t.Fatalf("错误码应为 %d,got %d(%v)", wantCode, code, err)
			}
			if msg := err.Error(); !strings.Contains(msg, tc.wantMsg) {
				t.Fatalf("错误信息应包含 %q,got %q", tc.wantMsg, msg)
			}
			if len(calls) != 1 {
				t.Fatalf("killFn 应恰好调用一次,got %d", len(calls))
			}
		})
	}
	// 成功路径
	var calls []processKillCall
	svc := processTestService(processKillStub(&calls))
	if err := svc.Kill(777, "kill"); err != nil {
		t.Fatalf("成功路径不应出错: %v", err)
	}
	if len(calls) != 1 || calls[0].sig != syscall.SIGKILL {
		t.Fatalf("成功路径调用不符: %+v", calls)
	}
}

// TestProcessStatusNormalize 状态归一:gopsutil sleep → sleeping,未知/空 → unknown。
func TestProcessStatusNormalize(t *testing.T) {
	cases := map[string]string{
		"running": "running", "sleep": "sleeping", "stop": "stop",
		"zombie": "zombie", "idle": "idle", "wait": "wait",
		"dead": "dead", "blocked": "unknown", "lock": "unknown", "": "unknown",
	}
	for in, want := range cases {
		got, ok := processStatusMap[in]
		if in == "" || !ok {
			// 空/未知值直接走 unknown 分支
			got = "unknown"
		}
		if got != want {
			t.Fatalf("状态 %q 归一应为 %q,got %q", in, want, got)
		}
	}
}

// TestProcessListSmoke 真实系统冒烟:结果非空、包含自身 pid、按 cpuPercent 降序(并列按 memory 降序)。
func TestProcessListSmoke(t *testing.T) {
	if testing.Short() {
		t.Skip("short 模式跳过(采集需 200ms 采样窗口)")
	}
	svc := NewProcessService()
	list, err := svc.List(context.Background())
	if err != nil {
		t.Fatalf("List 不应出错: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("进程列表不应为空")
	}
	foundSelf := false
	for i, info := range list {
		if info.PID == os.Getpid() {
			foundSelf = true
			if info.Name == "" {
				t.Fatalf("自身进程 name 不应为空: %+v", info)
			}
		}
		if info.Status == "" {
			t.Fatalf("status 不应为空字符串: %+v", info)
		}
		if info.Command == "" {
			t.Fatalf("command 不应为空(应回退 name): %+v", info)
		}
		if i > 0 {
			prev := list[i-1]
			if prev.CPUPercent < info.CPUPercent {
				t.Fatalf("排序不符:第 %d 项 cpuPercent %v < 后项 %v", i-1, prev.CPUPercent, info.CPUPercent)
			}
			if prev.CPUPercent == info.CPUPercent && prev.Memory < info.Memory {
				t.Fatalf("排序不符:第 %d 项并列时 memory %v < 后项 %v", i-1, prev.Memory, info.Memory)
			}
		}
	}
	if !foundSelf {
		t.Fatalf("进程列表应包含测试自身 pid %d", os.Getpid())
	}
}

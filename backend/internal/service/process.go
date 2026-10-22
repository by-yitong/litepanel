package service

import (
	"context"
	"errors"
	"os"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// 结束进程用的 signal 取值。
const (
	ProcessSignalTerm = "term"
	ProcessSignalKill = "kill"
)

// processCPUSampleInterval CPUPercent 两次采样之间的窗口时长。
const processCPUSampleInterval = 200 * time.Millisecond

// processStatusMap gopsutil 状态值 → 契约归一状态;未列出的值归 unknown。
var processStatusMap = map[string]string{
	"running": "running",
	"sleep":   "sleeping",
	"stop":    "stop",
	"zombie":  "zombie",
	"idle":    "idle",
	"wait":    "wait",
	"dead":    "dead",
}

// ProcessInfo 进程实时信息(纯采集,无持久化)。
type ProcessInfo struct {
	PID        int     `json:"pid"`        // 进程号
	PPID       int     `json:"ppid"`       // 父进程号
	Name       string  `json:"name"`       // 可执行名
	User       string  `json:"user"`       // 属主用户名(解析失败回退 uid 十进制字符串)
	Status     string  `json:"status"`     // running/sleeping/stop/zombie/idle/wait/dead/unknown
	CPUPercent float64 `json:"cpuPercent"` // CPU 占用百分比(约 200ms 采样窗口)
	MemPercent float64 `json:"memPercent"` // 内存百分比
	Memory     uint64  `json:"memory"`     // RSS 字节
	Threads    int     `json:"threads"`    // 线程数
	StartTime  string  `json:"startTime"`  // 启动时间 RFC3339(本地时区),失败空字符串
	Command    string  `json:"command"`    // 完整命令行,空/失败时回退 name
}

// ProcessService 系统进程管理:实时列表 + 结束进程。
type ProcessService struct {
	killFn  func(pid int, sig syscall.Signal) error
	selfPid func() int
}

// NewProcessService 构造进程服务(生产实现:syscall.Kill / os.Getpid)。
func NewProcessService() *ProcessService {
	return newProcessServiceWith(syscall.Kill, os.Getpid)
}

// newProcessServiceWith 可注入构造(测试用)。
func newProcessServiceWith(killFn func(pid int, sig syscall.Signal) error, selfPid func() int) *ProcessService {
	return &ProcessService{killFn: killFn, selfPid: selfPid}
}

// List 实时采集进程列表,按 cpuPercent 降序(并列按 memory 降序)。
// 采集流程:Pids → 逐个 NewProcess → CPUPercent 预热 → 睡 200ms → 二次 CPUPercent 为真实值。
// 除 name 外的字段获取失败一律零值兜底(僵尸进程也可见);name 取不到的进程跳过不返回。
func (s *ProcessService) List(ctx context.Context) ([]ProcessInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pids, err := process.Pids()
	if err != nil {
		return nil, Errf(500, "获取进程列表失败: %v", err)
	}
	procs := make([]*process.Process, 0, len(pids))
	for _, pid := range pids {
		p, err := process.NewProcess(pid)
		if err != nil {
			continue // 进程已退出
		}
		procs = append(procs, p)
	}
	// 预热:第一次 CPUPercent 建立基线,窗口后的第二次调用才是真实占用。
	for _, p := range procs {
		_, _ = p.CPUPercent()
	}
	time.Sleep(processCPUSampleInterval)

	result := make([]ProcessInfo, 0, len(procs))
	for _, p := range procs {
		name, err := p.Name()
		if err != nil || name == "" {
			continue // 取不到可执行名的进程(通常已退出)不返回
		}
		info := ProcessInfo{PID: int(p.Pid), Name: name}
		if ppid, err := p.Ppid(); err == nil {
			info.PPID = int(ppid)
		}
		info.User = processUsername(p)
		info.Status = processStatusOf(p)
		if cpu, err := p.CPUPercent(); err == nil {
			info.CPUPercent = cpu
		}
		if mp, err := p.MemoryPercent(); err == nil {
			info.MemPercent = float64(mp)
		}
		if mi, err := p.MemoryInfo(); err == nil && mi != nil {
			info.Memory = mi.RSS
		}
		if n, err := p.NumThreads(); err == nil {
			info.Threads = int(n)
		}
		if ct, err := p.CreateTime(); err == nil {
			info.StartTime = time.UnixMilli(ct).Format(time.RFC3339)
		}
		info.Command = processCommand(p, name)
		result = append(result, info)
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].CPUPercent != result[j].CPUPercent {
			return result[i].CPUPercent > result[j].CPUPercent
		}
		return result[i].Memory > result[j].Memory
	})
	return result, nil
}

// Kill 结束进程:signal ∈ term(SIGTERM)/kill(SIGKILL),缺省 term;单点 syscall.Kill,不杀进程组。
func (s *ProcessService) Kill(pid int, signal string) error {
	sig := syscall.SIGTERM
	switch signal {
	case "", ProcessSignalTerm:
	case ProcessSignalKill:
		sig = syscall.SIGKILL
	default:
		return Errf(400, "signal 仅支持 term/kill")
	}
	if pid <= 1 {
		return Errf(400, "拒绝结束 init 进程")
	}
	if s.selfPid() == pid {
		return Errf(400, "拒绝结束面板自身进程")
	}
	if err := s.killFn(pid, sig); err != nil {
		switch {
		case errors.Is(err, syscall.ESRCH):
			return Errf(404, "进程不存在")
		case errors.Is(err, syscall.EPERM):
			return Errf(403, "无权限结束该进程(面板进程权限不足)")
		default:
			return Errf(500, "结束进程失败: %v", err)
		}
	}
	return nil
}

// processUsername 属主用户名;Username() 失败时回退 uid 的十进制字符串。
func processUsername(p *process.Process) string {
	if u, err := p.Username(); err == nil && u != "" {
		return u
	}
	if uids, err := p.Uids(); err == nil && len(uids) > 0 {
		return strconv.FormatUint(uint64(uids[0]), 10)
	}
	return ""
}

// processStatusOf 归一进程状态:取 Status() 切片首个映射,未知值/空切片归 unknown。
func processStatusOf(p *process.Process) string {
	sts, err := p.Status()
	if err != nil || len(sts) == 0 {
		return "unknown"
	}
	if v, ok := processStatusMap[sts[0]]; ok {
		return v
	}
	return "unknown"
}

// processCommand 完整命令行(Cmdline 各元素空格连接);空(内核线程/僵尸)或失败时回退 name。
func processCommand(p *process.Process, name string) string {
	if args, err := p.CmdlineSlice(); err == nil && len(args) > 0 {
		if cmd := strings.Join(args, " "); cmd != "" {
			return cmd
		}
	}
	return name
}

package service

import (
	"context"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/sensors"
)

// ResourcesData 系统资源详情(契约字段,GET /system/resources;契约见 docs/api/system-resources.md)。
// tempC 一律 *float64,拿不到 → JSON null;gpus 拿不到/无 GPU → 空数组。
type ResourcesData struct {
	Uptime uint64          `json:"uptime"`
	CPU    ResourcesCPU    `json:"cpu"`
	Mem    ResourcesMem    `json:"mem"`
	Disks  []ResourcesDisk `json:"disks"`
	Net    ResourcesNet    `json:"net"`
	GPUs   []ResourcesGPU  `json:"gpus"`
}

// ResourcesCPU CPU 利用率分解/负载/温度。
type ResourcesCPU struct {
	Model   string   `json:"model"`
	Cores   int      `json:"cores"`   // 物理核(cpu.Info)
	Threads int      `json:"threads"` // 逻辑核(runtime.NumCPU)
	Percent float64  `json:"percent"`
	User    float64  `json:"user"`
	System  float64  `json:"system"`
	Iowait  float64  `json:"iowait"`
	Load1   float64  `json:"load1"`
	Load5   float64  `json:"load5"`
	Load15  float64  `json:"load15"`
	TempC   *float64 `json:"tempC"`
}

// ResourcesMem 内存(含 available 与 swap)。
type ResourcesMem struct {
	Total     uint64  `json:"total"`
	Used      uint64  `json:"used"`
	Available uint64  `json:"available"`
	Percent   float64 `json:"percent"`
	SwapTotal uint64  `json:"swapTotal"`
	SwapUsed  uint64  `json:"swapUsed"`
}

// ResourcesDisk 逐磁盘用量与读写累计(速率由前端差分;tempC 恒 nil,不做 SMART)。
type ResourcesDisk struct {
	Device     string   `json:"device"`
	Mount      string   `json:"mount"`
	Total      uint64   `json:"total"`
	Used       uint64   `json:"used"`
	Percent    float64  `json:"percent"`
	ReadBytes  uint64   `json:"readBytes"`
	WriteBytes uint64   `json:"writeBytes"`
	TempC      *float64 `json:"tempC"`
}

// ResourcesNet 网络累计收发字节(与 Overview 同口径,全接口聚合)。
type ResourcesNet struct {
	RxTotal uint64 `json:"rxTotal"`
	TxTotal uint64 `json:"txTotal"`
}

// ResourcesGPU 单块 GPU(best-effort,仅 nvidia-smi;mem 单位 MiB,即 nvidia-smi 原值)。
type ResourcesGPU struct {
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	UtilPercent float64  `json:"utilPercent"`
	MemUsed     uint64   `json:"memUsed"`
	MemTotal    uint64   `json:"memTotal"`
	TempC       *float64 `json:"tempC"`
}

// virtualFstypes 虚拟文件系统,不入逐磁盘列表。
var virtualFstypes = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "squashfs": true, "overlay": true,
	"proc": true, "sysfs": true, "devpts": true, "mqueue": true,
	"cgroup": true, "cgroup2": true, "iso9660": true, "efivarfs": true,
	"bpf": true, "tracefs": true, "debugfs": true,
}

// isVirtualFs 虚拟/临时文件系统或虚拟挂载点(/snap/、/boot/efi)→ 不采集。
func isVirtualFs(fstype, mount string) bool {
	if virtualFstypes[fstype] || strings.HasPrefix(fstype, "fuse.") {
		return true
	}
	return strings.HasPrefix(mount, "/snap/") || strings.HasPrefix(mount, "/boot/efi")
}

// ResourceService 系统资源详情采集(实时,无持久化;单项失败降级零值,不返回错误)。
type ResourceService struct {
	mu        sync.Mutex
	lastTimes *cpu.TimesStat // 上次 CPU 时间片采样,做 user/system/iowait 差分
	smiPath   string         // nvidia-smi 路径(空 = 每次 LookPath;测试可注入假脚本)
}

func newResourceService() *ResourceService {
	return &ResourceService{}
}

// Resources 采集系统资源详情。任何单项采集失败仅降级零值/空集合,整体不报错。
func (s *ResourceService) Resources() (*ResourcesData, error) {
	data := &ResourcesData{Disks: []ResourcesDisk{}, GPUs: []ResourcesGPU{}}

	if hi, err := host.Info(); err == nil {
		data.Uptime = hi.Uptime
	}

	// CPU:model/物理核取 cpu.Info;percent 200ms 采样;user/system/iowait 用 Times 差分
	data.CPU.Threads = runtime.NumCPU()
	if infos, err := cpu.Info(); err == nil && len(infos) > 0 {
		data.CPU.Model = infos[0].ModelName
		data.CPU.Cores = int(infos[0].Cores)
	}
	if percents, err := cpu.Percent(200*time.Millisecond, false); err == nil && len(percents) > 0 {
		data.CPU.Percent = percents[0]
	}
	data.CPU.User, data.CPU.System, data.CPU.Iowait = s.cpuUsage()
	if avg, err := load.Avg(); err == nil {
		data.CPU.Load1, data.CPU.Load5, data.CPU.Load15 = avg.Load1, avg.Load5, avg.Load15
	}
	data.CPU.TempC = cpuTempC()

	if vm, err := mem.VirtualMemory(); err == nil {
		data.Mem.Total = vm.Total
		data.Mem.Used = vm.Used
		data.Mem.Available = vm.Available
		data.Mem.Percent = vm.UsedPercent
	}
	if sw, err := mem.SwapMemory(); err == nil {
		data.Mem.SwapTotal = sw.Total
		data.Mem.SwapUsed = sw.Used
	}

	data.Disks = s.disks()

	if io, err := net.IOCounters(false); err == nil && len(io) > 0 {
		data.Net.RxTotal = io[0].BytesRecv
		data.Net.TxTotal = io[0].BytesSent
	}

	data.GPUs = s.gpus()
	return data, nil
}

// cpuUsage 两次 cpu.Times 采样差分出 user/system/iowait 百分比;
// 首次调用(无基线)或采集失败 → 0。差分总量非正(间隔过短/时钟回拨)→ 该项 0。
func (s *ResourceService) cpuUsage() (user, system, iowait float64) {
	now, err := cpu.Times(false)
	if err != nil || len(now) == 0 {
		return 0, 0, 0
	}
	cur := now[0]
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastTimes != nil {
		if dTotal := cur.Total() - s.lastTimes.Total(); dTotal > 0 {
			user = clampPercent((cur.User - s.lastTimes.User) / dTotal * 100)
			system = clampPercent((cur.System - s.lastTimes.System) / dTotal * 100)
			iowait = clampPercent((cur.Iowait - s.lastTimes.Iowait) / dTotal * 100)
		}
	}
	s.lastTimes = &cur
	return user, system, iowait
}

// clampPercent 负差分(采样抖动)归零,避免出现负占比。
func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

// cpuTempC 关键 CPU 温度:优先名字含 coretemp/package/x86_pkg 的传感器取最高;
// 没有则退回全部传感器最高值;都没有 → nil(JSON null)。
func cpuTempC() *float64 {
	// v4 温度传感器已独立为 sensors 包
	temps, err := sensors.SensorsTemperatures()
	if err != nil || len(temps) == 0 {
		return nil
	}
	keyTemp := math.NaN()
	anyTemp := math.NaN()
	for _, ts := range temps {
		if ts.Temperature <= 0 {
			continue
		}
		if math.IsNaN(anyTemp) || ts.Temperature > anyTemp {
			anyTemp = ts.Temperature
		}
		key := strings.ToLower(ts.SensorKey)
		if strings.Contains(key, "coretemp") || strings.Contains(key, "package") || strings.Contains(key, "x86_pkg") {
			if math.IsNaN(keyTemp) || ts.Temperature > keyTemp {
				keyTemp = ts.Temperature
			}
		}
	}
	pick := keyTemp
	if math.IsNaN(pick) {
		pick = anyTemp
	}
	if math.IsNaN(pick) {
		return nil
	}
	return &pick
}

// disks 逐物理挂载点用量 + 按设备名匹配读写累计(失败降级 0);tempC 恒 nil(不做 SMART)。
func (s *ResourceService) disks() []ResourcesDisk {
	out := []ResourcesDisk{}
	parts, err := disk.Partitions(false)
	if err != nil {
		return out
	}
	ios, _ := disk.IOCounters() // 全部设备;失败时读写累计恒 0,不影响用量
	for _, p := range parts {
		if isVirtualFs(strings.ToLower(p.Fstype), p.Mountpoint) {
			continue
		}
		item := ResourcesDisk{Device: p.Device, Mount: p.Mountpoint}
		if du, err := disk.Usage(p.Mountpoint); err == nil {
			item.Total, item.Used, item.Percent = du.Total, du.Used, du.UsedPercent
		}
		if stat, ok := ios[strings.TrimPrefix(p.Device, "/dev/")]; ok {
			item.ReadBytes, item.WriteBytes = stat.ReadBytes, stat.WriteBytes
		}
		out = append(out, item)
	}
	return out
}

// smiBin nvidia-smi 可执行路径:测试注入优先,否则每次 LookPath(命中才采集)。
func (s *ResourceService) smiBin() string {
	if s.smiPath != "" {
		return s.smiPath
	}
	p, _ := exec.LookPath("nvidia-smi")
	return p
}

// gpus 经 nvidia-smi 采集 GPU 指标(best-effort):
// LookPath 未命中/执行失败/输出空 → 空数组;单行解析失败跳过该行。mem 单位 MiB。
func (s *ResourceService) gpus() []ResourcesGPU {
	out := []ResourcesGPU{}
	smi := s.smiBin()
	if smi == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, smi,
		"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu",
		"--format=csv,noheader,nounits")
	outBytes, err := cmd.Output()
	if err != nil || len(outBytes) == 0 {
		return out
	}
	for _, line := range strings.Split(string(outBytes), "\n") {
		fields := strings.Split(strings.TrimSpace(line), ",")
		if len(fields) < 6 {
			continue // 空行/字段不足:跳过该行
		}
		idx, errIdx := strconv.Atoi(strings.TrimSpace(fields[0]))
		util, errUtil := strconv.ParseFloat(strings.TrimSpace(fields[2]), 64)
		memUsed, errUsed := strconv.ParseUint(strings.TrimSpace(fields[3]), 10, 64)
		memTotal, errTotal := strconv.ParseUint(strings.TrimSpace(fields[4]), 10, 64)
		temp, errTemp := strconv.ParseFloat(strings.TrimSpace(fields[5]), 64)
		if errIdx != nil || errUtil != nil || errUsed != nil || errTotal != nil || errTemp != nil {
			continue // 任何解析失败:跳过该行
		}
		tempC := temp
		out = append(out, ResourcesGPU{
			Index:       idx,
			Name:        strings.TrimSpace(fields[1]),
			UtilPercent: util,
			MemUsed:     memUsed,
			MemTotal:    memTotal,
			TempC:       &tempC,
		})
	}
	return out
}

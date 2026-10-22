package service

import (
	"runtime"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"gorm.io/gorm"

	"litepanel/internal/model"
)

// OverviewData 概览数据(契约字段)。
type OverviewData struct {
	CPU struct {
		Percent float64 `json:"percent"`
		Cores   int     `json:"cores"`
		Model   string  `json:"model"`
	} `json:"cpu"`
	Mem struct {
		Total   uint64  `json:"total"`
		Used    uint64  `json:"used"`
		Percent float64 `json:"percent"`
	} `json:"mem"`
	Swap struct {
		Total uint64 `json:"total"`
		Used  uint64 `json:"used"`
	} `json:"swap"`
	Disk struct {
		Total   uint64  `json:"total"`
		Used    uint64  `json:"used"`
		Percent float64 `json:"percent"`
	} `json:"disk"`
	Load struct {
		Load1  float64 `json:"load1"`
		Load5  float64 `json:"load5"`
		Load15 float64 `json:"load15"`
	} `json:"load"`
	Uptime uint64 `json:"uptime"`
	Net    struct {
		RxTotal uint64 `json:"rxTotal"`
		TxTotal uint64 `json:"txTotal"`
	} `json:"net"`
	Platform string `json:"platform"`
	Hostname string `json:"hostname"`
	Kernel   string `json:"kernel"`
	Arch     string `json:"arch"`
	Counts   struct {
		Apps              int64 `json:"apps"`
		AppsRunning       int64 `json:"appsRunning"`
		Runtimes          int64 `json:"runtimes"`
		TasksRunning      int64 `json:"tasksRunning"`
		Containers        int64 `json:"containers"`
		ContainersRunning int64 `json:"containersRunning"`
	} `json:"counts"`
}

// DashboardService 系统概览。
type DashboardService struct {
	db     *gorm.DB
	docker *DockerService
	shares *ShareService // 共享计数用(v0.7.2;nil 时 shared* 恒 0)
}

// MineData 个人概览载荷(v0.5,GET /dashboard/mine;不含系统级指标)。
// v0.7.2 起 counts 新增 crons/databases/containers/sharedSites/sharedContainers 五项。
type MineData struct {
	Username string `json:"username"`
	Counts   struct {
		Apps         int64 `json:"apps"`
		AppsRunning  int64 `json:"appsRunning"`
		Sites        int64 `json:"sites"`
		TasksRunning int64 `json:"tasksRunning"`
		Crons        int64 `json:"crons"`       // 我的计划任务
		Databases    int64 `json:"databases"`   // 我的数据库
		Containers   int64 `json:"containers"`  // 我的容器(docker 标签归属;admin 全量)
		SharedSites  int64 `json:"sharedSites"` // 共享给我的站点(admin 恒 0)
		// SharedContainers 共享给我的容器(admin 恒 0)
		SharedContainers int64 `json:"sharedContainers"`
	} `json:"counts"`
}

// Mine 个人概览:按 viewer Scope 统计自己的应用/站点/运行中任务(admin 为全量计数)。
func (s *DashboardService) Mine(viewer *Viewer) (*MineData, error) {
	data := &MineData{}
	if viewer != nil {
		data.Username = viewer.Username
	}
	q := Scope(s.db.Model(&model.App{}), viewer)
	if err := q.Count(&data.Counts.Apps).Error; err != nil {
		return nil, Errf(500, "统计应用失败: %v", err)
	}
	if err := Scope(s.db.Model(&model.App{}), viewer).Where("status = ?", model.AppStatusRunning).Count(&data.Counts.AppsRunning).Error; err != nil {
		return nil, Errf(500, "统计应用失败: %v", err)
	}
	if err := Scope(s.db.Model(&model.Site{}), viewer).Count(&data.Counts.Sites).Error; err != nil {
		return nil, Errf(500, "统计站点失败: %v", err)
	}
	if err := Scope(s.db.Model(&model.Task{}), viewer).Where("status = ?", model.TaskStatusRunning).Count(&data.Counts.TasksRunning).Error; err != nil {
		return nil, Errf(500, "统计任务失败: %v", err)
	}
	// v0.7.2:计划任务/数据库(归属计数)
	if err := Scope(s.db.Model(&model.CronJob{}), viewer).Count(&data.Counts.Crons).Error; err != nil {
		return nil, Errf(500, "统计计划任务失败: %v", err)
	}
	if err := Scope(s.db.Model(&model.DbDatabase{}), viewer).Count(&data.Counts.Databases).Error; err != nil {
		return nil, Errf(500, "统计数据库失败: %v", err)
	}
	// 容器按 litepanel.owner 标签归属:admin 全量,普通用户仅自己名下;
	// 查询失败仅计数 0(未装 Docker/守护进程异常时概览仍可用)
	if viewer != nil {
		if items, err := s.docker.ListContainers(); err == nil {
			for i := range items {
				if viewer.IsAdmin || items[i].Owner == viewer.Username {
					data.Counts.Containers++
				}
			}
		}
	}
	// 共享给我的资源计数(admin 恒 0;share 服务未接线时恒 0)
	if s.shares != nil && viewer != nil && !viewer.IsAdmin {
		for key := range s.shares.PermIndex(viewer) {
			switch {
			case strings.HasPrefix(key, model.ShareResSite+":"):
				data.Counts.SharedSites++
			case strings.HasPrefix(key, model.ShareResContainer+":"):
				data.Counts.SharedContainers++
			}
		}
	}
	return data, nil
}

func newDashboardService(db *gorm.DB, docker *DockerService) *DashboardService {
	// 预热 gopsutil 采样基线,后续 interval=0 调用才有差值
	_, _ = cpu.Percent(0, false)
	return &DashboardService{db: db, docker: docker}
}

// Overview 采集系统概览。
func (s *DashboardService) Overview() (*OverviewData, error) {
	data := &OverviewData{}

	if percents, err := cpu.Percent(200*time.Millisecond, false); err == nil && len(percents) > 0 {
		data.CPU.Percent = percents[0]
	}
	data.CPU.Cores = runtime.NumCPU()
	if infos, err := cpu.Info(); err == nil && len(infos) > 0 {
		data.CPU.Model = infos[0].ModelName
	}

	if vm, err := mem.VirtualMemory(); err == nil {
		data.Mem.Total = vm.Total
		data.Mem.Used = vm.Used
		data.Mem.Percent = vm.UsedPercent
	}
	if sw, err := mem.SwapMemory(); err == nil {
		data.Swap.Total = sw.Total
		data.Swap.Used = sw.Used
	}
	if du, err := disk.Usage("/"); err == nil {
		data.Disk.Total = du.Total
		data.Disk.Used = du.Used
		data.Disk.Percent = du.UsedPercent
	}
	if avg, err := load.Avg(); err == nil {
		data.Load.Load1 = avg.Load1
		data.Load.Load5 = avg.Load5
		data.Load.Load15 = avg.Load15
	}
	if hi, err := host.Info(); err == nil {
		data.Uptime = hi.Uptime
		data.Platform = hi.Platform
		data.Hostname = hi.Hostname
		data.Kernel = hi.KernelVersion
	}
	data.Arch = runtime.GOARCH
	if io, err := net.IOCounters(false); err == nil && len(io) > 0 {
		data.Net.RxTotal = io[0].BytesRecv
		data.Net.TxTotal = io[0].BytesSent
	}

	s.db.Model(&model.App{}).Count(&data.Counts.Apps)
	s.db.Model(&model.App{}).Where("status = ?", model.AppStatusRunning).Count(&data.Counts.AppsRunning)
	s.db.Model(&model.Runtime{}).Count(&data.Counts.Runtimes)
	s.db.Model(&model.Task{}).Where("status = ?", model.TaskStatusRunning).Count(&data.Counts.TasksRunning)
	if containers, err := s.docker.ListContainers(); err == nil {
		data.Counts.Containers = int64(len(containers))
		for _, c := range containers {
			if c.State == "running" {
				data.Counts.ContainersRunning++
			}
		}
	}
	return data, nil
}

package service

import (
	"net"
	"runtime"

	"github.com/shirou/gopsutil/v4/host"

	"litepanel/internal/config"
)

// SystemInfoData 系统信息(契约字段)。
type SystemInfoData struct {
	OS              string     `json:"os"`
	Platform        string     `json:"platform"`
	PlatformVersion string     `json:"platformVersion"`
	Kernel          string     `json:"kernel"`
	Arch            string     `json:"arch"`
	Hostname        string     `json:"hostname"`
	PanelVersion    string     `json:"panelVersion"`
	DataDir         string     `json:"dataDir"`
	Docker          DockerInfo `json:"docker"`
}

// SystemService 系统信息。
type SystemService struct {
	cfg    *config.Config
	docker *DockerService
}

func newSystemService(cfg *config.Config, docker *DockerService) *SystemService {
	return &SystemService{cfg: cfg, docker: docker}
}

// Info 采集系统信息。
func (s *SystemService) Info() (*SystemInfoData, error) {
	data := &SystemInfoData{
		Arch:         runtime.GOARCH,
		PanelVersion: config.Version,
		DataDir:      s.cfg.DataDir,
		Docker:       s.docker.Info(),
	}
	if hi, err := host.Info(); err == nil {
		data.OS = hi.OS
		data.Platform = hi.Platform
		data.PlatformVersion = hi.PlatformVersion
		data.Kernel = hi.KernelVersion
		data.Hostname = hi.Hostname
	}
	return data, nil
}

// SystemSummaryData 系统摘要(v0.16,登录即可见的轻量系统信息,不含 DataDir/Docker)。
type SystemSummaryData struct {
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Platform        string `json:"platform"`
	PlatformVersion string `json:"platformVersion"`
	Kernel          string `json:"kernel"`
	Arch            string `json:"arch"`
	IP              string `json:"ip"`
	BootTime        uint64 `json:"bootTime"`
	Uptime          uint64 `json:"uptime"`
	PanelVersion    string `json:"panelVersion"`
}

// Summary 采集系统摘要:单项失败降级零值/空串,整体不报错(与 Resources 同风格)。
func (s *SystemService) Summary() (*SystemSummaryData, error) {
	data := &SystemSummaryData{
		Arch:         runtime.GOARCH,
		IP:           outboundIP(),
		PanelVersion: config.Version,
	}
	if hi, err := host.Info(); err == nil {
		data.Hostname = hi.Hostname
		data.OS = hi.OS
		data.Platform = hi.Platform
		data.PlatformVersion = hi.PlatformVersion
		data.Kernel = hi.KernelVersion
		data.BootTime = hi.BootTime
		data.Uptime = hi.Uptime
	}
	return data, nil
}

// outboundIP 取主用出网口 IPv4:① UDP dial 8.8.8.8(不真正发包)的本端地址;
// ② 遍历网卡取第一个非 loopback 的 IPv4;③ 均失败返回空串。
func outboundIP() string {
	if conn, err := net.Dial("udp", "8.8.8.8:80"); err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP.To4() != nil {
			return addr.IP.String()
		}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return ""
}

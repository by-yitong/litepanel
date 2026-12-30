package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"gorm.io/gorm"

	"litepanel/internal/agentcore"
	"litepanel/internal/config"
)

// SettingAgentConfig 内置 server-agent 配置的 settings 键(JSON,见 agentcore.Config)。
const SettingAgentConfig = "agent_config"

// AgentService 内置 server-agent:把服务器当云主机直接读写/跑命令(等同 root)。
// 仅管理员可用(API 层 admin 组门控);配置存 LP settings 表,审计走 LP Audit。
type AgentService struct {
	cfg      *config.Config
	settings *SettingsService
	mu       sync.Mutex
	core     *agentcore.Core
}

func newAgentService(cfg *config.Config, db *gorm.DB, settings *SettingsService) *AgentService {
	return &AgentService{cfg: cfg, settings: settings}
}

// Config 当前生效配置:settings 存量覆盖默认值。
// 默认工作目录优先 /home/dev/projects(开发服务器约定),不存在则数据目录;
// 后台任务日志落数据目录 agent-jobs。
func (s *AgentService) Config() agentcore.Config {
	cfg := agentcore.Config{
		DefaultWorkdir: s.cfg.DataDir,
		JobDir:         filepath.Join(s.cfg.DataDir, "agent-jobs"),
	}
	if _, err := os.Stat("/home/dev/projects"); err == nil {
		cfg.DefaultWorkdir = "/home/dev/projects"
	}
	if raw, ok := s.settings.GetSetting(SettingAgentConfig); ok && raw != "" {
		var saved agentcore.Config
		if json.Unmarshal([]byte(raw), &saved) == nil {
			if len(saved.AllowedRoots) > 0 {
				cfg.AllowedRoots = saved.AllowedRoots
			}
			if saved.MaxReadBytes > 0 {
				cfg.MaxReadBytes = saved.MaxReadBytes
			}
			if saved.MaxOutputBytes > 0 {
				cfg.MaxOutputBytes = saved.MaxOutputBytes
			}
			if saved.DefaultTimeout > 0 {
				cfg.DefaultTimeout = saved.DefaultTimeout
			}
			if saved.MaxTimeout > 0 {
				cfg.MaxTimeout = saved.MaxTimeout
			}
			if saved.DefaultWorkdir != "" {
				cfg.DefaultWorkdir = saved.DefaultWorkdir
			}
			if saved.JobDir != "" {
				cfg.JobDir = saved.JobDir
			}
		}
	}
	cfg.Defaults()
	return cfg
}

// UpdateConfig 保存配置到 settings 并重建 core(后台任务表随之清空,日志文件保留)。
func (s *AgentService) UpdateConfig(cfg agentcore.Config) (agentcore.Config, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return cfg, Errf(400, "配置编码失败: %v", err)
	}
	if err := s.settings.SetSetting(SettingAgentConfig, string(raw)); err != nil {
		return cfg, err
	}
	s.mu.Lock()
	s.core = nil
	s.mu.Unlock()
	return s.Config(), nil
}

func (s *AgentService) getCore() *agentcore.Core {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.core == nil {
		s.core = agentcore.New(s.Config())
	}
	return s.core
}

// Tools 工具清单(name/description/inputSchema)。
func (s *AgentService) Tools() []agentcore.Tool {
	return s.getCore().Tools()
}

// Call 执行工具;未知工具返回 404 结构化错误。
func (s *AgentService) Call(name string, args map[string]any) (any, error) {
	if args == nil {
		args = map[string]any{}
	}
	for _, t := range s.getCore().Tools() {
		if t.Name == name {
			return t.Run(args)
		}
	}
	return nil, ErrfHint(404, "先 GET /api/v1/agent/tools 查看工具清单", "未知 agent 工具: %s", name)
}

// Package config 负责加载面板配置(端口、数据目录、静态资源目录)。
package config

import (
	"log"
	"os"
	"path/filepath"
)

// Version 面板版本号。
const Version = "0.7.3"

// Config 面板运行配置。
type Config struct {
	Port    string // 监听端口
	DataDir string // 数据目录
	Dist    string // 前端静态资源目录,空表示仅提供 API
	WWWRoot string // 静态站点默认根目录基址
}

// Load 从环境变量加载配置并解析最终生效值。
func Load() *Config {
	cfg := &Config{
		Port:    envOr("LITEPANEL_PORT", "8899"),
		DataDir: resolveDataDir(),
		Dist:    resolveDist(),
	}
	cfg.WWWRoot = resolveWWWRoot(cfg.DataDir)
	if cfg.Dist == "" {
		log.Printf("[litepanel] 未检测到前端静态资源目录,仅提供 API")
	}
	return cfg
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// resolveDataDir 依次尝试:环境变量 → /opt/litepanel(可写)→ ./data。
func resolveDataDir() string {
	if v := os.Getenv("LITEPANEL_DATA_DIR"); v != "" {
		return v
	}
	if dir := tryWritableDir("/opt/litepanel"); dir != "" {
		return dir
	}
	return "./data"
}

// resolveWWWRoot 环境变量 LITEPANEL_WWWROOT 覆盖,默认 <DataDir>/wwwroot。
func resolveWWWRoot(dataDir string) string {
	if v := os.Getenv("LITEPANEL_WWWROOT"); v != "" {
		return v
	}
	return filepath.Join(dataDir, "wwwroot")
}

func tryWritableDir(p string) string {
	if err := os.MkdirAll(p, 0o755); err != nil {
		return ""
	}
	probe := filepath.Join(p, ".write-check")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return ""
	}
	_ = os.Remove(probe)
	return p
}

// resolveDist 依次尝试:环境变量 → ../frontend/dist → ./frontend/dist。
func resolveDist() string {
	if v := os.Getenv("LITEPANEL_DIST"); v != "" {
		if isDir(v) {
			return v
		}
		return ""
	}
	for _, p := range []string{"../frontend/dist", "./frontend/dist"} {
		if isDir(p) {
			return p
		}
	}
	return ""
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

package config

import (
	"path/filepath"
	"testing"
)

// TestLoadWWWRoot WWWRoot 解析:默认 <DataDir>/wwwroot,LITEPANEL_WWWROOT 覆盖。
func TestLoadWWWRoot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LITEPANEL_DATA_DIR", dir)
	t.Setenv("LITEPANEL_WWWROOT", "")

	cfg := Load()
	if want := filepath.Join(dir, "wwwroot"); cfg.WWWRoot != want {
		t.Fatalf("默认 WWWRoot 应为 %s,实际 %s", want, cfg.WWWRoot)
	}

	custom := filepath.Join(dir, "custom-www")
	t.Setenv("LITEPANEL_WWWROOT", custom)
	cfg = Load()
	if cfg.WWWRoot != custom {
		t.Fatalf("LITEPANEL_WWWROOT 覆盖未生效: %s", cfg.WWWRoot)
	}
}

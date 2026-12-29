package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLoadHomeBase 家目录基址解析:LITEPANEL_HOME_BASE 覆盖;
// 非 root 默认 <DataDir>/home,root 默认 /home。
// LITEPANEL_WWWROOT 仅作旧目录迁移源(LegacyWWWRoot)。
func TestLoadHomeBase(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LITEPANEL_DATA_DIR", dir)
	t.Setenv("LITEPANEL_HOME_BASE", "")
	t.Setenv("LITEPANEL_WWWROOT", "")

	cfg := Load()
	wantHome := "/home"
	if os.Geteuid() != 0 {
		wantHome = filepath.Join(dir, "home")
	}
	if cfg.HomeBase != wantHome {
		t.Fatalf("默认 HomeBase 应为 %s,实际 %s", wantHome, cfg.HomeBase)
	}
	if want := filepath.Join(dir, "wwwroot"); cfg.LegacyWWWRoot != want {
		t.Fatalf("默认 LegacyWWWRoot 应为 %s,实际 %s", want, cfg.LegacyWWWRoot)
	}

	customHome := filepath.Join(dir, "custom-home")
	customLegacy := filepath.Join(dir, "custom-www")
	t.Setenv("LITEPANEL_HOME_BASE", customHome)
	t.Setenv("LITEPANEL_WWWROOT", customLegacy)
	cfg = Load()
	if cfg.HomeBase != customHome {
		t.Fatalf("LITEPANEL_HOME_BASE 覆盖未生效: %s", cfg.HomeBase)
	}
	if cfg.LegacyWWWRoot != customLegacy {
		t.Fatalf("LITEPANEL_WWWROOT 迁移源覆盖未生效: %s", cfg.LegacyWWWRoot)
	}
}

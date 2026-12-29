package service

import (
	"strings"
	"testing"
)

func TestDockerInstallScript(t *testing.T) {
	script, err := dockerInstallScript()
	if err != nil {
		t.Skipf("当前环境无受支持包管理器: %v", err)
	}
	for _, want := range []string{"docker", "compose"} {
		if !strings.Contains(script, want) {
			t.Fatalf("安装脚本缺少 %q:\n%s", want, script)
		}
	}
	// apt/dnf 路线须含官方仓库与回退说明;apk 为发行版包路线
	if lookPathOK("apt-get") || lookPathOK("dnf") || lookPathOK("yum") {
		if !strings.Contains(script, "download.docker.com") {
			t.Fatalf("安装脚本未走官方 Docker 仓库:\n%s", script)
		}
		if !strings.Contains(script, "回退") {
			t.Fatalf("安装脚本缺少发行版包回退:\n%s", script)
		}
	}
}

func TestDockerInvalidate(t *testing.T) {
	d := newDockerService()
	d.cached = DockerInfo{Installed: true, Version: "x"}
	d.Invalidate()
	if d.cached.Installed || !d.checked.IsZero() {
		t.Fatalf("Invalidate 后缓存未清: %+v checked=%v", d.cached, d.checked)
	}
}

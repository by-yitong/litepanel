package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"litepanel/internal/model"
)

// TestRuntimeDependenciesUseVenv dependencies 端 useVenv:<workdir>/.venv/bin 不存在 → 400;
// 存在时任务 PATH 前置顺序为 <workdir>/.venv/bin → <runtime bin> → $PATH。
func TestRuntimeDependenciesUseVenv(t *testing.T) {
	rs, _ := newTestRuntimeService(t)
	rt := withReadyRuntime(t, rs, "node", "22.11.0", false)
	workdir := t.TempDir()

	// 400:.venv/bin 不存在
	_, err := rs.Dependencies(nil, rt.ID, workdir, nil, "echo hi", true)
	var he *HTTPError
	if !errors.As(err, &he) || he.Code != 400 || he.Msg != "虚拟环境不存在,请先在工作目录创建 .venv" {
		t.Fatalf("应返回 400「虚拟环境不存在」,实际: %v", err)
	}

	// 创建 .venv/bin 后:args 与 command 双缺仍 400(venv 校验在前、参数校验在后)
	venvBin := filepath.Join(workdir, ".venv", "bin")
	if err := os.MkdirAll(venvBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.Dependencies(nil, rt.ID, workdir, nil, "", true); err == nil {
		t.Fatal("args 与 command 双缺应 400")
	}

	// command 模式写 $PATH 到文件:venv bin 与 runtime bin 都注入且 venv 在前
	// (bash -lc 为登录 shell,profile 会再前置自有条目,故断言相对顺序而非前缀)
	task, err := rs.Dependencies(nil, rt.ID, workdir, nil, "echo $PATH > path.txt", true)
	if err != nil {
		t.Fatalf("Dependencies 失败: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		lt, err := rs.Tasks.Get(task.ID)
		if err != nil {
			t.Fatalf("查询任务失败: %v", err)
		}
		if lt.Status == model.TaskStatusSuccess || lt.Status == model.TaskStatusFailed {
			if lt.Status != model.TaskStatusSuccess {
				t.Fatalf("依赖任务应成功: %s %s", lt.Status, lt.Error)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("依赖任务等待超时")
		}
		time.Sleep(50 * time.Millisecond)
	}
	data, err := os.ReadFile(filepath.Join(workdir, "path.txt"))
	if err != nil {
		t.Fatalf("读取 path.txt 失败: %v", err)
	}
	got := strings.TrimSpace(string(data))
	venvIdx := strings.Index(got, venvBin)
	rtIdx := strings.Index(got, filepath.Dir(rt.BinPath))
	if venvIdx < 0 || rtIdx < 0 || venvIdx > rtIdx {
		t.Fatalf("PATH 应含 venv bin 且先于 runtime bin:\n got %s\n venv@%d runtime@%d", got, venvIdx, rtIdx)
	}

	// useVenv=false 不要求 .venv 存在(回归)
	plainDir := t.TempDir()
	if _, err := rs.Dependencies(nil, rt.ID, plainDir, nil, "echo hi", false); err != nil {
		t.Fatalf("useVenv=false 不应要求 venv: %v", err)
	}
}

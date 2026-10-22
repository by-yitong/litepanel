package service

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResourceServiceGPUParse 假 nvidia-smi 脚本:合法行解析,坏行跳过。
func TestResourceServiceGPUParse(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "nvidia-smi")
	content := "#!/bin/sh\necho '0, NVIDIA GeForce RTX 3060, 12, 1024, 12288, 46'\necho 'garbage-line'\n"
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := &ResourceService{smiPath: script}
	gpus := svc.gpus()
	if len(gpus) != 1 {
		t.Fatalf("应解析出 1 块 GPU(坏行跳过): %+v", gpus)
	}
	g := gpus[0]
	if g.Index != 0 || g.Name != "NVIDIA GeForce RTX 3060" || g.UtilPercent != 12 || g.MemUsed != 1024 || g.MemTotal != 12288 {
		t.Fatalf("GPU 字段不符: %+v", g)
	}
	if g.TempC == nil || *g.TempC != 46 {
		t.Fatalf("GPU 温度不符: %+v", g.TempC)
	}
}

// TestResourceServiceGPUNotFound smi 不可执行 → 空数组(非 nil)。
func TestResourceServiceGPUNotFound(t *testing.T) {
	svc := &ResourceService{smiPath: filepath.Join(t.TempDir(), "no-such-nvidia-smi")}
	gpus := svc.gpus()
	if gpus == nil || len(gpus) != 0 {
		t.Fatalf("无 GPU 应返回空数组: %+v", gpus)
	}
}

// TestResourceServiceGPUEmptyOutput smi 存在但输出空 → 空数组。
func TestResourceServiceGPUEmptyOutput(t *testing.T) {
	script := filepath.Join(t.TempDir(), "nvidia-smi")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc := &ResourceService{smiPath: script}
	gpus := svc.gpus()
	if gpus == nil || len(gpus) != 0 {
		t.Fatalf("空输出应返回空数组: %+v", gpus)
	}
}

// TestIsVirtualFs 虚拟 fstype / fuse.* / 虚拟挂载点过滤。
func TestIsVirtualFs(t *testing.T) {
	cases := []struct {
		fstype, mount string
		want          bool
	}{
		{"ext4", "/", false},
		{"btrfs", "/mnt/data", false},
		{"xfs", "/home", false},
		{"tmpfs", "/run", true},
		{"devtmpfs", "/dev", true},
		{"squashfs", "/run/media/x", true},
		{"overlay", "/var/lib/docker/overlay2/x", true},
		{"proc", "/proc", true},
		{"sysfs", "/sys", true},
		{"cgroup2", "/sys/fs/cgroup", true},
		{"iso9660", "/run/media/cdrom", true},
		{"efivarfs", "/sys/firmware/efi/efivars", true},
		{"fuse.snapfuse", "/snap/core/1", true},
		{"ext4", "/snap/core/1", true}, // 挂载点前缀 /snap/ 亦排除
		{"vfat", "/boot/efi", true},    // /boot/efi 亦排除
		{"tmpfs", "/mnt/usb", true},    // fstype 优先于挂载点
	}
	for _, tc := range cases {
		if got := isVirtualFs(tc.fstype, tc.mount); got != tc.want {
			t.Fatalf("isVirtualFs(%q, %q) = %v, want %v", tc.fstype, tc.mount, got, tc.want)
		}
	}
}

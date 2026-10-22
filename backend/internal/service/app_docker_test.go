package service

import (
	"reflect"
	"testing"

	"litepanel/internal/model"
)

// TestBuildRunArgsGolden docker run 参数构造黄金测试(不 exec)。
func TestBuildRunArgsGolden(t *testing.T) {
	app := &model.App{
		ID:    7,
		Name:  "web",
		Image: "nginx:1.27",
		Ports: []model.PortMapping{
			{Host: 8080, Container: 80, Protocol: ""},
			{Host: 53, Container: 53, Protocol: "udp"},
			{Host: 9000, Container: 9000, Protocol: "tcp"},
		},
		Volumes: []model.VolumeMapping{
			{Host: "/srv/www", Container: "/usr/share/nginx/html"},
		},
		Env: []model.EnvVar{
			{Name: "TZ", Value: "Asia/Shanghai"},
		},
	}
	want := []string{
		"run", "-d",
		"--name", "lp-7-web",
		"--restart", "unless-stopped",
		"--label", "litepanel.owner=admin",
		"-p", "8080:80",
		"-p", "53:53/udp",
		"-p", "9000:9000",
		"-v", "/srv/www:/usr/share/nginx/html",
		"-e", "TZ=Asia/Shanghai",
		"nginx:1.27",
	}
	got := BuildRunArgs(ContainerNameForApp(app), app, "admin")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("参数不符:\n got %v\nwant %v", got, want)
	}
}

func TestBuildRunArgsMinimal(t *testing.T) {
	app := &model.App{ID: 1, Name: "mini", Image: "alpine"}
	// 无归属(owner 为空)时不输出 label
	want := []string{"run", "-d", "--name", "lp-1-mini", "--restart", "unless-stopped", "alpine"}
	got := BuildRunArgs(ContainerNameForApp(app), app, "")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("参数不符:\n got %v\nwant %v", got, want)
	}
}

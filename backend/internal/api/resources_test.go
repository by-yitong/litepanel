package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"litepanel/internal/service"
)

// TestSystemResourcesAdminOnly 非 admin 调系统资源详情 → 403 需要管理员权限。
func TestSystemResourcesAdminOnly(t *testing.T) {
	e := newEnv(t)
	bToken, _ := createUserViaAPI(t, e, "frank")

	resp := e.do(t, http.MethodGet, "/api/v1/system/resources", nil, bToken)
	out := expectEnvelope(t, resp, 403)
	if out["message"] != "需要管理员权限" {
		t.Fatalf("应 403 需要管理员权限,实际: %v", out["message"])
	}
}

// TestSystemResourcesOK admin 请求 → 200,data 含全部顶层契约键,gpus 为数组。
func TestSystemResourcesOK(t *testing.T) {
	e := newEnv(t)

	resp := e.do(t, http.MethodGet, "/api/v1/system/resources", nil, e.token)
	out := expectEnvelope(t, resp, 200)
	data, okData := out["data"].(map[string]any)
	if !okData {
		t.Fatalf("data 应为对象: %v", out["data"])
	}
	for _, key := range []string{"uptime", "cpu", "mem", "disks", "net", "gpus"} {
		if _, ok := data[key]; !ok {
			t.Fatalf("data 缺少契约键 %s: %v", key, data)
		}
	}
	if _, ok := data["gpus"].([]any); !ok {
		t.Fatalf("gpus 应为数组: %v", data["gpus"])
	}
	if _, ok := data["disks"].([]any); !ok {
		t.Fatalf("disks 应为数组: %v", data["disks"])
	}
}

// TestSystemResourcesContractKeys 序列化契约校验:构造 ResourceService 返回结构(假数据),
// marshal 后必须含全部契约键(顶层 + cpu + mem + disks[0] + net + gpus[0])。
func TestSystemResourcesContractKeys(t *testing.T) {
	temp := 35.0
	data := service.ResourcesData{
		Uptime: 813634,
		CPU: service.ResourcesCPU{
			Model: "AMD Ryzen 7 5800H", Cores: 4, Threads: 4,
			Percent: 2.0, User: 1.0, System: 0.5, Iowait: 0,
			Load1: 0.11, Load5: 0.08, Load15: 0.03, TempC: &temp,
		},
		Mem: service.ResourcesMem{
			Total: 8589934592, Used: 3080296832, Available: 5106597888,
			Percent: 35.9, SwapTotal: 2147483648, SwapUsed: 0,
		},
		Disks: []service.ResourcesDisk{{
			Device: "/dev/sda1", Mount: "/", Total: 512110190592, Used: 1024, Percent: 0.1,
			ReadBytes: 123456, WriteBytes: 654321, TempC: nil,
		}},
		Net:  service.ResourcesNet{RxTotal: 123456789, TxTotal: 987654321},
		GPUs: []service.ResourcesGPU{{Index: 0, Name: "NVIDIA GeForce RTX 3060", UtilPercent: 12.0, MemUsed: 1024, MemTotal: 12288, TempC: &temp}},
	}

	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	wantTop := []string{"uptime", "cpu", "mem", "disks", "net", "gpus"}
	for _, key := range wantTop {
		if _, ok := m[key]; !ok {
			t.Fatalf("顶层缺少契约键 %s: %s", key, raw)
		}
	}
	assertKeys(t, raw, m, "cpu", []string{
		"model", "cores", "threads", "percent", "user", "system", "iowait",
		"load1", "load5", "load15", "tempC",
	})
	assertKeys(t, raw, m, "mem", []string{"total", "used", "available", "percent", "swapTotal", "swapUsed"})

	disks, ok := m["disks"].([]any)
	if !ok || len(disks) != 1 {
		t.Fatalf("disks 序列化应为 1 元素数组: %s", raw)
	}
	assertKeysOn(t, raw, disks[0], "disks[0]", []string{
		"device", "mount", "total", "used", "percent", "readBytes", "writeBytes", "tempC",
	})

	gpus, ok := m["gpus"].([]any)
	if !ok || len(gpus) != 1 {
		t.Fatalf("gpus 序列化应为 1 元素数组: %s", raw)
	}
	assertKeysOn(t, raw, gpus[0], "gpus[0]", []string{
		"index", "name", "utilPercent", "memUsed", "memTotal", "tempC",
	})
}

func assertKeys(t *testing.T, raw []byte, m map[string]any, section string, keys []string) {
	t.Helper()
	sub, ok := m[section].(map[string]any)
	if !ok {
		t.Fatalf("%s 应序列化为对象: %s", section, raw)
	}
	assertKeysOn(t, raw, sub, section, keys)
}

func assertKeysOn(t *testing.T, raw []byte, obj any, label string, keys []string) {
	t.Helper()
	sub, ok := obj.(map[string]any)
	if !ok {
		t.Fatalf("%s 应为对象: %s", label, raw)
	}
	for _, key := range keys {
		if _, ok := sub[key]; !ok {
			t.Fatalf("%s 缺少契约键 %s: %s", label, key, raw)
		}
	}
}

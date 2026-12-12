package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestNavMenuWhitelist 白名单 14 项、顺序即默认序(/trash 紧随 /files,/waf 在 /firewall 之前);固定项仅 / 与 /settings。
func TestNavMenuWhitelist(t *testing.T) {
	want := []string{"/", "/sites", "/databases", "/store", "/docker", "/files", "/trash", "/runtimes", "/terminal", "/crons", "/logs", "/waf", "/firewall", "/settings"}
	if !reflect.DeepEqual(NavMenuIDs, want) {
		t.Fatalf("白名单不符: %v", NavMenuIDs)
	}
	if len(NavMenuIDs) != 14 {
		t.Fatalf("白名单应 14 项: %d", len(NavMenuIDs))
	}
	if ValidNavMenuID("/apps") {
		t.Fatal("/apps 已移除菜单,不应在白名单")
	}
	for _, id := range NavMenuIDs {
		if !ValidNavMenuID(id) {
			t.Fatalf("白名单 id %s 应合法", id)
		}
	}
	if !IsFixedNavMenu("/") || !IsFixedNavMenu("/settings") {
		t.Fatal("/ 与 /settings 应为固定项")
	}
	for _, id := range []string{"/sites", "/docker", ""} {
		if IsFixedNavMenu(id) {
			t.Fatalf("%s 不应为固定项", id)
		}
	}
}

// TestNavPrefsNormalize 规范化:剔除未知 id、保序、去重、空输出为数组。
func TestNavPrefsNormalize(t *testing.T) {
	cases := []struct {
		name       string
		in         NavPrefs
		wantOrder  []string
		wantHidden []string
	}{
		{
			name:       "剔除未知并保序去重",
			in:         NavPrefs{Order: []string{"/docker", "/hack", "/", "/docker", "/files", "/"}, Hidden: []string{"/store", "/nope", "/store"}},
			wantOrder:  []string{"/docker", "/", "/files"},
			wantHidden: []string{"/store"},
		},
		{
			name:       "空输入输出空数组",
			in:         NavPrefs{},
			wantOrder:  []string{},
			wantHidden: []string{},
		},
		{
			name:       "全默认顺序不变",
			in:         NavPrefs{Order: append([]string{}, NavMenuIDs...)},
			wantOrder:  NavMenuIDs,
			wantHidden: []string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := tc.in
			p.Normalize()
			if !reflect.DeepEqual(p.Order, tc.wantOrder) {
				t.Fatalf("order = %v, want %v", p.Order, tc.wantOrder)
			}
			if !reflect.DeepEqual(p.Hidden, tc.wantHidden) {
				t.Fatalf("hidden = %v, want %v", p.Hidden, tc.wantHidden)
			}
		})
	}
}

// TestNavPrefsJSON NavPrefs 序列化字段名 order/hidden。
func TestNavPrefsJSON(t *testing.T) {
	data, err := json.Marshal(&NavPrefs{Order: []string{"/"}, Hidden: []string{"/store"}})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["order"]; !ok {
		t.Fatalf("缺少 order 字段: %s", data)
	}
	if _, ok := out["hidden"]; !ok {
		t.Fatalf("缺少 hidden 字段: %s", data)
	}
}

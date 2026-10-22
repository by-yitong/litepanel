package service

import "testing"

// TestDockerOwnerFromLabels docker ps 的 Labels 字段(逗号分隔 k=v)解析归属标签。
func TestDockerOwnerFromLabels(t *testing.T) {
	cases := []struct {
		labels string
		want   string
	}{
		{"litepanel.owner=admin", "admin"},
		{"litepanel.owner=admin,maintainer=foo", "admin"},
		{"maintainer=foo,litepanel.owner=alice,traefik.enable=true", "alice"},
		{"litepanel.owner=", ""},
		{"Maintainer=foo", ""},
		{"litepanel.owner=bob.smith", "bob.smith"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := dockerOwnerFromLabels(tc.labels); got != tc.want {
			t.Fatalf("dockerOwnerFromLabels(%q) = %q, want %q", tc.labels, got, tc.want)
		}
	}
}

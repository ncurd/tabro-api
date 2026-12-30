package aliyun

import (
	"slices"
	"testing"
)

func TestDashScopeImageEndpointSupportAndCatalogAgree(t *testing.T) {
	const workspace = "https://ws-example.cn-beijing.maas.aliyuncs.com"
	for _, tc := range []struct {
		url  string
		size int
	}{
		{"", 9},
		{"https://dashscope.aliyuncs.com/api/v1/", 9},
		{"https://trial.cn-beijing.maas.aliyuncs.com", 9},
		{workspace, 13},
		{workspace + ":443/api/v1", 13},
		{"https://ws-example.cn-beijing.maas.aliyuncs.cn/", 13},
		{"https://dashscope-intl.aliyuncs.com", 0},
		{"https://token-plan.cn-beijing.maas.aliyuncs.com", 0},
		{"https://user@dashscope.aliyuncs.com", 0},
		{"https://nested.ws.cn-beijing.maas.aliyuncs.com", 0},
		{"https://bad_ws.cn-beijing.maas.aliyuncs.com", 0},
		{"http://dashscope.aliyuncs.com", 0},
		{workspace + ".example.org", 0},
		{workspace + "/compatible-mode/v1", 0},
		{workspace + "/api%2fv1", 0},
		{workspace + "/api/v1?m=123", 0},
		{workspace + ":9010", 0},
		{workspace + "/#test", 0},
	} {
		t.Run(tc.url, func(t *testing.T) {
			ids := DashScopeImageModelIDs(tc.url)
			if len(ids) != tc.size {
				t.Fatalf("expected %d image IDs, got %d", tc.size, len(ids))
			}
			for _, id := range slices.Concat(imageModels, nativeImageModels, []string{"qwen-plus", "gpt-image-2", "qwen-image-2.0-unknown"}) {
				if SupportsDashScopeImageModel(tc.url, id) != slices.Contains(ids, id) {
					t.Errorf("image availability and suggestions disagree for %s", id)
				}
			}
			for _, id := range ids {
				if !IsDashScopeImageModel(id) {
					t.Errorf("suggestion %s lacks a DashScope image adapter", id)
				}
			}
		})
	}
}

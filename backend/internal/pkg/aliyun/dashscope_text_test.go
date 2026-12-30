package aliyun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDashScopeTextModelsShareDocumentedLimitsAndFrontendIDs(t *testing.T) {
	ids := DashScopeTextModelIDs("")
	seen := make(map[string]bool)
	for _, id := range ids {
		entry, known := LookupTextModel(id)
		if !known || !entry.DefaultSuggestion || seen[id] || !IsDashScopeTextModel(id) {
			t.Fatalf("unknown or duplicate native text model %s", id)
		}
		seen[id] = true
	}
	for _, host := range []string{"https://dashscope.aliyuncs.com", "https://ab-123.cn-beijing.maas.aliyuncs.com/api/v1/"} {
		if !slices.Equal(ids, DashScopeTextModelIDs(host)) || !SupportsDashScopeTextModel(host, "qwen-plus") {
			t.Fatalf("missing DashScope text catalogue on %s", host)
		}
	}
	for _, host := range []string{"http://dashscope.aliyuncs.com", "https://dashscope.aliyuncs.com/compatible-mode/v1", "https://dashscope-intl.aliyuncs.com", "https://token-plan.cn-beijing.maas.aliyuncs.com", "https://user@dashscope.aliyuncs.com", "https://dashscope.aliyuncs.com?x=1"} {
		if len(DashScopeTextModelIDs(host)) != 0 || SupportsDashScopeTextModel(host, "qwen-plus") {
			t.Fatalf("unexpected native text endpoint %s", host)
		}
	}
	for _, model := range []string{"qwen-plus-invalid", "qwen-image-3.0", "qwen-audio-3.0-asr-flash", "MiniMax/MiniMax-M4", "qwen3.8-omni-flash"} {
		if IsDashScopeTextModel(model) {
			t.Fatalf("unexpected native text model %s", model)
		}
	}
	data := filepath.Join("..", "..", "..", "..", "frontend", "src", "data")
	if _, err := os.Stat(data); os.IsNotExist(err) {
		t.Skip("backend-only checkout")
	}
	raw, err := os.ReadFile(filepath.Join(data, "aliyunDashScopeTextModels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var frontend []string
	if err := json.Unmarshal(raw, &frontend); err != nil || !slices.Equal(ids, frontend) {
		t.Fatal("frontend DashScope text suggestions differ from the server")
	}
}

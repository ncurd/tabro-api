package aliyun

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestDocumentedTextCatalogHasUniqueExactIDsAndSources(t *testing.T) {
	seen := make(map[string]bool)
	for _, model := range textModels {
		id := strings.ToLower(model.ID)
		if id == "" || seen[id] {
			t.Fatalf("empty or duplicate model ID %q", model.ID)
		}
		seen[id] = true
		source, err := url.Parse(model.Source)
		if err != nil || source.Scheme != "https" || !(source.Hostname() == "help.aliyun.com" || strings.HasSuffix(source.Hostname(), ".alibabacloud.com") || source.Hostname() == "www.alibabacloud.com") {
			t.Errorf("%s has no official Alibaba Cloud source: %s", model.ID, model.Source)
		}
		if model.MaxInputTokens < 0 || model.MaxOutputTokens < 0 || model.ContextWindow < 0 {
			t.Errorf("%s has a negative capability", model.ID)
		}
	}
	for _, id := range []string{"qwen4-max", "qwen3.8-max", "qwen3-coder-next", "glm-5.3", "deepseek-v4.1-flash"} {
		if entry, ok := LookupTextModel(id); !ok || entry.MaxInputTokens == 0 || entry.MaxOutputTokens == 0 {
			t.Errorf("missing documented capability for %s", id)
		}
	}
	for _, id := range []string{"qwen4-max-invented", "glm-5.3-custom", "deepseek-v4.1-flash-20990101", "openrouter/qwen4-max"} {
		if _, ok := LookupTextModel(id); ok {
			t.Errorf("invented an exact capability for %s", id)
		}
	}
}

func TestOfficialCompatibleEndpointHostnames(t *testing.T) {
	for _, address := range []string{"https://dashscope.aliyuncs.com/compatible-mode/v1", "https://coding.dashscope.aliyuncs.com/v1", "https://coding-intl.dashscope.aliyuncs.com/v1", "https://dashscope-intl.aliyuncs.com/compatible-mode/v1", "https://dashscope-us.aliyuncs.com/compatible-mode/v1", "https://DASHSCOPE.ALIYUNCS.CN/compatible-mode/v1", "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"} {
		if !IsCompatibleBaseURL(address) {
			t.Errorf("unrecognized official endpoint: %s", address)
		}
	}
	for _, address := range []string{"https://dashscope.aliyuncs.com.evil.example/v1", "https://example.com/dashscope.aliyuncs.com/v1", "https://notdashscope.aliyuncs.com/v1", "https://api.openai.com/v1", "https://dashscope.aliyuncs.com@evil.example/v1", "https://workspace.cn-beijing.maas.aliyuncs.com.evil.example/v1", "dashscope.aliyuncs.com/v1", ""} {
		if IsCompatibleBaseURL(address) {
			t.Errorf("misclassified endpoint: %s", address)
		}
	}
}

func TestFrontendAndBackendAliyunSuggestionsStayInSync(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "frontend", "src", "data", "aliyunTextModels.json")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		t.Skip("frontend sources are absent from this backend-only checkout")
	}
	if err != nil {
		t.Fatal(err)
	}
	var frontendIDs []string
	if err := json.Unmarshal(raw, &frontendIDs); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(DefaultTextModelIDs(), frontendIDs) {
		t.Fatal("frontend suggestions differ from the documented backend catalogue")
	}
	raw, err = os.ReadFile(filepath.Join(filepath.Dir(path), "aliyunBeijingTextModels.json"))
	if err != nil {
		t.Fatal(err)
	}
	var beijingIDs []string
	for _, model := range textModels {
		if model.DefaultSuggestion && model.BeijingOnly {
			beijingIDs = append(beijingIDs, model.ID)
		}
	}
	if err = json.Unmarshal(raw, &frontendIDs); err != nil || !slices.Equal(beijingIDs, frontendIDs) {
		t.Fatal("Beijing-only suggestions differ from the backend catalogue", err)
	}
}

func TestBeijingTextModelSuggestionsAndHistoricalMappings(t *testing.T) {
	beijing := CompatibleModelIDs("https://dashscope.aliyuncs.com/compatible-mode/v1")
	workspace := CompatibleModelIDs("https://workspace.cn-beijing.maas.aliyuncs.cn/compatible-mode/v1")
	overseas := CompatibleModelIDs("https://workspace.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1")
	for _, id := range []string{"MiniMax/MiniMax-M4", "kimi/kimi-k3.1-pro", "ZHIPU/GLM-5.4", "stepfun/step-5", "qwen3.5-ocr"} {
		if !slices.Contains(beijing, id) || !slices.Contains(workspace, id) || slices.Contains(overseas, id) {
			t.Errorf("%q is not scoped to Beijing", id)
		}
	}
	for _, id := range []string{"qwen3-coder-next", "qwen4-max-preview", "qwen4.0-max-preview", "qwen3.6-max-preview"} {
		if _, ok := LookupTextModel(id); !ok || slices.Contains(beijing, id) {
			t.Errorf("retired model %q should remain available only through explicit mappings", id)
		}
	}
}

func TestQianwenRegionalEndpoints(t *testing.T) {
	for _, host := range []string{"cn-beijing.maas.qianwenaiapi.com", "maas.qianwenaiapi.com", "CN-BEIJING.MAAS.QIANWENAIAPI.COM"} {
		root := "https://" + host
		compatible := root + "/compatible-mode/v1"
		if !IsCompatibleBaseURL(compatible) || !IsBeijingTextEndpoint(compatible) || !IsBeijingImageEndpoint(compatible) {
			t.Errorf("missing compatible capabilities for %q", host)
		}
		if !slices.Equal(CompatibleModelIDs(compatible), CompatibleModelIDs("https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1")) {
			t.Errorf("expected full compatible Beijing catalog at %q", host)
		}
		if !IsQianwenRegionalHost(host) || !SupportsDashScopeTextModel(root+"/api/v1", "qwen4-max") || !SupportsDashScopeImageModel(root, "qwen-image-3.0") {
			t.Errorf("missing native capabilities for %q", host)
		}
		if SupportsDashScopeTextModel(compatible, "qwen4-max") || IsBeijingImageEndpoint(root+"/api/v1") {
			t.Errorf("protocol paths are not interchangeable at %q", host)
		}
	}
	for _, prefix := range []string{"ap-southeast-1", "eu-central-1", "ap-northeast-1", "cn-hongkong", "us-east-1", "token-plan"} {
		host := prefix + ".maas.qianwenaiapi.com"
		root := "https://" + host
		url := root + "/compatible-mode/v1"
		if !IsCompatibleBaseURL(url) || IsBeijingTextEndpoint(url) || IsBeijingImageEndpoint(url) || SupportsDashScopeTextModel(root, "qwen4-max") || IsQianwenRegionalHost(host) != (prefix != "token-plan") {
			t.Errorf("unexpected endpoint capabilities for %q", host)
		}
	}
	for _, host := range []string{"cn-beijing.maas.qianwenaiapi.com.invalid", "bad.maas.qianwenaiapi.com", "user@cn-beijing.maas.qianwenaiapi.com", "cn-beijing.maas.qianwenaiapi.com@invalid.example", "invalid.example/maas.qianwenaiapi.com"} {
		url := "https://" + host + "/compatible-mode/v1"
		if IsCompatibleBaseURL(url) || IsBeijingTextEndpoint(url) || IsBeijingImageEndpoint(url) {
			t.Errorf("unexpected account classification for %q", host)
		}
	}
}

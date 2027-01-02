package bootstrap

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
)

// redirectAIAPI 把 aiapi-network 的默认地址指向测试服务。
func redirectAIAPI(t *testing.T, baseURL string) {
	t.Helper()
	original := hostedGateways["aiapi-network"]
	t.Cleanup(func() { hostedGateways["aiapi-network"] = original })
	replaced := original
	replaced.baseURL = baseURL
	hostedGateways["aiapi-network"] = replaced
}

func TestAIAPINeedsOnlyAKey(t *testing.T) {
	cfg := Config{
		Provider:  "aiapi-network",
		ModelName: "glm-5.3-flash",
		Providers: map[string]ProviderConfig{"aiapi-network": {APIKey: "aiapi_test"}},
	}
	cfg.FillDefaults()
	if err := cfg.ValidateBase(); err != nil {
		t.Fatalf("只有 key 的配置应当有效: %v", err)
	}
	pc := cfg.Providers["aiapi-network"]
	if got := pc.withGatewayDefaults("aiapi-network").BaseURL; got != "https://api.aiapi.network/v1" {
		t.Errorf("base URL = %q", got)
	}
	if got, err := pc.ProviderType("aiapi-network"); err != nil || got != "openrouter" {
		t.Errorf("protocol = %q, %v", got, err)
	}

	cfg.Providers["aiapi-network"] = ProviderConfig{}
	if err := cfg.ValidateBase(); err == nil {
		t.Error("缺少 key 时应当报错")
	}
}

func TestAIAPIRequestUsesItsOwnAddressAndKey(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "other-router")
	t.Setenv("OPENAI_API_KEY", "other-openai")
	server, calls := fakeGateway(t)
	redirectAIAPI(t, server.URL+"/v1")

	generateOnce(t, "aiapi-network", ProviderConfig{APIKey: "aiapi_test"}, agentcore.WithThinking(agentcore.ThinkingHigh))

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	call := (*calls)[0]
	if call.path != "/v1/chat/completions" {
		t.Errorf("path = %q", call.path)
	}
	if got := call.header.Get("Authorization"); got != "Bearer aiapi_test" {
		t.Errorf("Authorization = %q", got)
	}
	if got := call.header.Get("X-Title"); got != "novel-studio" {
		t.Errorf("X-Title = %q", got)
	}
	reasoning, _ := call.body["reasoning"].(map[string]any)
	if reasoning["effort"] != "high" {
		t.Errorf("reasoning = %v, want effort high", call.body["reasoning"])
	}
}

func TestAIAPIEmbeddingUsesItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)
	redirectAIAPI(t, server.URL+"/v1")
	cfg := Config{
		Provider:  "aiapi-network",
		ModelName: "glm-5.3-flash",
		Providers: map[string]ProviderConfig{"aiapi-network": {APIKey: "aiapi_test"}},
	}
	embedder, enabled, err := NewRAGEmbedderWithOverride(cfg, RAGEmbeddingConfig{Enabled: true, Provider: "aiapi-network", Model: "text-embedding"})
	if err != nil || !enabled {
		t.Fatalf("enabled = %v, err = %v", enabled, err)
	}
	if _, err := embedder.Embed(context.Background(), "ping"); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].path != "/v1/embeddings" {
		t.Fatalf("calls = %+v, want one to /v1/embeddings", *calls)
	}
	if got := (*calls)[0].header.Get("Authorization"); got != "Bearer aiapi_test" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestSetupOffersAIAPI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	choice := slices.IndexFunc(setupProviders, func(p setupProvider) bool { return p.name == "aiapi-network" })
	if choice < 0 {
		t.Fatal("首次引导缺少 AI API")
	}
	answers := filepath.Join(t.TempDir(), "answers")
	input := strings.Join([]string{strconv.Itoa(choice + 1), "aiapi_test", "", "glm-5.3-flash", ""}, "\n")
	if err := os.WriteFile(answers, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(answers)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	stdin := os.Stdin
	os.Stdin = file
	t.Cleanup(func() { os.Stdin = stdin })

	path := filepath.Join(t.TempDir(), "config.json")
	if _, err := RunSetupAt(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pc := cfg.Providers["aiapi-network"]
	if cfg.Provider != "aiapi-network" || cfg.ModelName != "glm-5.3-flash" || pc.APIKey != "aiapi_test" || pc.BaseURL != "https://api.aiapi.network/v1" || pc.Type != "" {
		t.Errorf("provider = %q, config = %+v", cfg.Provider, pc)
	}
}

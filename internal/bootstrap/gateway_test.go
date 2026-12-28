package bootstrap

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
)

type gatewayCall struct {
	path   string
	header http.Header
	body   map[string]any
}

// fakeGateway 记录收到的请求，并按路径返回最小的合法响应。
func fakeGateway(t *testing.T) (*httptest.Server, *[]gatewayCall) {
	t.Helper()
	var calls []gatewayCall
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		call := gatewayCall{path: r.URL.Path, header: r.Header.Clone()}
		if err := json.Unmarshal(raw, &call.body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		calls = append(calls, call)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			_, _ = io.WriteString(w, `{"data":[{"index":0,"embedding":[0.1,0.2]}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	return server, &calls
}

// officialGateway 把 trustedrouter 的官方地址指向测试服务。
func officialGateway(t *testing.T, baseURL string) {
	t.Helper()
	original := hostedGateways["trustedrouter"]
	t.Cleanup(func() { hostedGateways["trustedrouter"] = original })
	replaced := original
	replaced.baseURL = baseURL
	hostedGateways["trustedrouter"] = replaced
}

func generateOnce(t *testing.T, provider string, pc ProviderConfig, opts ...agentcore.CallOption) {
	t.Helper()
	model, err := createModelFromConfig(provider, "deepseek/deepseek-v4-pro", pc, map[string]agentcore.ChatModel{})
	if err != nil {
		t.Fatal(err)
	}
	messages := []agentcore.Message{{Role: agentcore.RoleUser, Content: []agentcore.ContentBlock{agentcore.TextBlock("ping")}}}
	if _, err := model.Generate(context.Background(), messages, nil, opts...); err != nil {
		t.Fatal(err)
	}
}

func TestTrustedRouterNeedsOnlyAKey(t *testing.T) {
	cfg := Config{
		Provider:  "trustedrouter",
		ModelName: "deepseek/deepseek-v4-pro",
		Providers: map[string]ProviderConfig{"trustedrouter": {APIKey: "sk-tr-test"}},
	}
	cfg.FillDefaults()
	if err := cfg.ValidateBase(); err != nil {
		t.Fatalf("只有 key 的配置应当有效: %v", err)
	}
	pc := cfg.Providers["trustedrouter"]
	if got := pc.withGatewayDefaults("trustedrouter").BaseURL; got != "https://api.trustedrouter.com/v1" {
		t.Errorf("base URL = %q", got)
	}
	if got, err := pc.ProviderType("trustedrouter"); err != nil || got != "openrouter" {
		t.Errorf("protocol = %q, %v", got, err)
	}

	cfg.Providers["trustedrouter"] = ProviderConfig{}
	if err := cfg.ValidateBase(); err == nil {
		t.Error("缺少 key 时应当报错")
	}
}

func TestTrustedRouterRequestGoesToItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)
	officialGateway(t, server.URL+"/v1")

	generateOnce(t, "trustedrouter", ProviderConfig{APIKey: "sk-tr-test"}, agentcore.WithThinking(agentcore.ThinkingHigh))

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	call := (*calls)[0]
	if call.path != "/v1/chat/completions" {
		t.Errorf("path = %q", call.path)
	}
	if got := call.header.Get("Authorization"); got != "Bearer sk-tr-test" {
		t.Errorf("Authorization = %q", got)
	}
	if got := call.header.Get("X-Title"); got != "novel-studio" {
		t.Errorf("X-Title = %q", got)
	}
	reasoning, _ := call.body["reasoning"].(map[string]any)
	if reasoning["effort"] != "high" {
		t.Errorf("reasoning = %v, want effort high", call.body["reasoning"])
	}
	for _, field := range []string{"provider", "transforms", "plugins", "usage", "session_id"} {
		if _, ok := call.body[field]; ok {
			t.Errorf("请求体不应包含 %q", field)
		}
	}
}

func TestTrustedRouterTitleStaysWithItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)

	generateOnce(t, "trustedrouter", ProviderConfig{APIKey: "sk-tr-test", BaseURL: server.URL + "/v1"})
	generateOnce(t, "openrouter", ProviderConfig{APIKey: "sk-or-test", BaseURL: server.URL + "/v1"})
	officialGateway(t, server.URL+"/v1")
	generateOnce(t, "trustedrouter", ProviderConfig{
		APIKey: "sk-tr-test",
		Extra:  map[string]any{"headers": map[string]any{"x-title": "my-book", "X-Team": "a"}},
	})

	if len(*calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(*calls))
	}
	for i, name := range []string{"自定义地址", "openrouter"} {
		if got := (*calls)[i].header.Get("X-Title"); got == "novel-studio" {
			t.Errorf("%s 不应收到 X-Title: novel-studio", name)
		}
	}
	if got := (*calls)[2].header.Get("X-Title"); got != "my-book" {
		t.Errorf("用户配置的 X-Title 应当优先，得到 %q", got)
	}
	if got := (*calls)[2].header.Get("X-Team"); got != "a" {
		t.Errorf("X-Team = %q", got)
	}
}

func TestTrustedRouterEmbeddingUsesItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)
	officialGateway(t, server.URL+"/v1")
	cfg := Config{
		Provider:  "trustedrouter",
		ModelName: "deepseek/deepseek-v4-pro",
		Providers: map[string]ProviderConfig{"trustedrouter": {APIKey: "sk-tr-test"}},
	}
	embedder, enabled, err := NewRAGEmbedderWithOverride(cfg, RAGEmbeddingConfig{Enabled: true, Provider: "trustedrouter", Model: "text-embedding"})
	if err != nil || !enabled {
		t.Fatalf("enabled = %v, err = %v", enabled, err)
	}
	if _, err := embedder.Embed(context.Background(), "ping"); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 || (*calls)[0].path != "/v1/embeddings" {
		t.Fatalf("calls = %+v, want one to /v1/embeddings", *calls)
	}
	if got := (*calls)[0].header.Get("Authorization"); got != "Bearer sk-tr-test" {
		t.Errorf("Authorization = %q", got)
	}
}

func TestSetupOffersTrustedRouter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	choice := slices.IndexFunc(setupProviders, func(p setupProvider) bool { return p.name == "trustedrouter" })
	if choice < 0 {
		t.Fatal("首次引导缺少 TrustedRouter")
	}
	answers := filepath.Join(t.TempDir(), "answers")
	input := strings.Join([]string{strconv.Itoa(choice + 1), "sk-tr-test", "", "deepseek/deepseek-v4-pro", ""}, "\n")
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
	pc := cfg.Providers["trustedrouter"]
	if cfg.Provider != "trustedrouter" || pc.APIKey != "sk-tr-test" || pc.BaseURL != "https://api.trustedrouter.com/v1" || pc.Type != "" {
		t.Errorf("provider = %q, config = %+v", cfg.Provider, pc)
	}
}

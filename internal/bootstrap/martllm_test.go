package bootstrap

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
)

// officialMartLLM 把 martllm 的官方地址指向测试服务。
func officialMartLLM(t *testing.T, baseURL string) {
	t.Helper()
	original := hostedGateways["martllm"]
	t.Cleanup(func() { hostedGateways["martllm"] = original })
	replaced := original
	replaced.baseURL = baseURL
	hostedGateways["martllm"] = replaced
}

func TestMartLLMNeedsOnlyAKey(t *testing.T) {
	cfg := Config{
		Provider:  "martllm",
		ModelName: "deepseek/deepseek-v4-pro",
		Providers: map[string]ProviderConfig{"martllm": {APIKey: "sk-m-test"}},
	}
	cfg.FillDefaults()
	if err := cfg.ValidateBase(); err != nil {
		t.Fatalf("只有 key 的配置应当有效: %v", err)
	}
	pc := cfg.Providers["martllm"]
	if got := pc.withGatewayDefaults("martllm").BaseURL; got != "https://api.martllm.com/v1" {
		t.Errorf("base URL = %q", got)
	}
	if got, err := pc.ProviderType("martllm"); err != nil || got != "openrouter" {
		t.Errorf("protocol = %q, %v", got, err)
	}

	cfg.Providers["martllm"] = ProviderConfig{}
	if err := cfg.ValidateBase(); err == nil {
		t.Error("缺少 key 时应当报错")
	}
}

func TestMartLLMRequestGoesToItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)
	officialMartLLM(t, server.URL+"/v1")

	generateOnce(t, "martllm", ProviderConfig{APIKey: "sk-m-test"}, agentcore.WithThinking(agentcore.ThinkingHigh))

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	call := (*calls)[0]
	if call.path != "/v1/chat/completions" {
		t.Errorf("path = %q", call.path)
	}
	if got := call.header.Get("Authorization"); got != "Bearer sk-m-test" {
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

func TestMartLLMTitleStaysWithItsOwnAddress(t *testing.T) {
	server, calls := fakeGateway(t)

	generateOnce(t, "martllm", ProviderConfig{APIKey: "sk-m-test", BaseURL: server.URL + "/v1"})

	if len(*calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(*calls))
	}
	if got := (*calls)[0].header.Get("X-Title"); got == "novel-studio" {
		t.Error("自定义地址不应收到 X-Title: novel-studio")
	}
}

func TestSetupOffersMartLLM(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	choice := slices.IndexFunc(setupProviders, func(p setupProvider) bool { return p.name == "martllm" })
	if choice < 0 {
		t.Fatal("首次引导缺少 MartLLM")
	}
	answers := filepath.Join(t.TempDir(), "answers")
	input := strings.Join([]string{strconv.Itoa(choice + 1), "sk-m-test", "", "deepseek/deepseek-v4-pro", ""}, "\n")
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
	pc := cfg.Providers["martllm"]
	if cfg.Provider != "martllm" || pc.APIKey != "sk-m-test" || pc.BaseURL != "https://api.martllm.com/v1" || pc.Type != "" {
		t.Errorf("provider = %q, config = %+v", cfg.Provider, pc)
	}
}

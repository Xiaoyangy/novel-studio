package bootstrap

import (
	"maps"
	"strings"
)

// hostedGateway 描述一个内置托管网关：名称不在 litellm 注册表中，沿用其中某个 provider 的协议。
type hostedGateway struct {
	protocol string            // 沿用的 litellm provider 协议
	baseURL  string            // base_url 留空时使用的官方地址
	headers  map[string]string // 只发给上面的官方地址
}

var hostedGateways = map[string]hostedGateway{
	"trustedrouter": {
		protocol: "openrouter",
		baseURL:  "https://api.trustedrouter.com/v1",
		headers:  map[string]string{"X-Title": "novel-studio"},
	},
	"aiapi-network": {
		protocol: "openrouter",
		baseURL:  "https://api.aiapi.network/v1",
		headers:  map[string]string{"X-Title": "novel-studio"},
	},
}

func hostedGatewayFor(name string) (hostedGateway, bool) {
	gateway, ok := hostedGateways[strings.ToLower(strings.TrimSpace(name))]
	return gateway, ok
}

// withGatewayDefaults 为内置托管网关补上官方地址和请求头，其他 provider 原样返回。
// 地址必须在这里补全：协议适配层的默认地址属于另一家服务，留空会把密钥发过去。
func (pc ProviderConfig) withGatewayDefaults(name string) ProviderConfig {
	gateway, ok := hostedGatewayFor(name)
	if !ok {
		return pc
	}
	if strings.TrimSpace(pc.BaseURL) == "" {
		pc.BaseURL = gateway.baseURL
	}
	if strings.TrimRight(strings.TrimSpace(pc.BaseURL), "/") != gateway.baseURL {
		return pc
	}
	configured, ok := pc.Extra["headers"].(map[string]any)
	if !ok && pc.Extra["headers"] != nil {
		return pc // 格式不对的 headers 留给适配层报错
	}
	headers := make(map[string]any, len(gateway.headers)+len(configured))
	for key, value := range gateway.headers {
		if !hasHeader(configured, key) {
			headers[key] = value
		}
	}
	maps.Copy(headers, configured)
	extra := make(map[string]any, len(pc.Extra)+1)
	maps.Copy(extra, pc.Extra)
	extra["headers"] = headers
	pc.Extra = extra
	return pc
}

func hasHeader(headers map[string]any, name string) bool {
	for key := range headers {
		if strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

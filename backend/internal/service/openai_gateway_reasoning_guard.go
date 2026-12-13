package service

// 新版模型（如 gpt-6.3-astra）不接受 reasoning.effort = "none"：
//
//	400 unsupported_value: Unsupported value: 'none' is not supported with the
//	'gpt-6.3-astra' model. Supported values are: 'low', 'medium', 'high', 'xhigh', 'max'.
//
// 老客户端不认识新模型，会按默认值发 "none"，于是整轮失败。
// 这里在网关层做兼容：模型明确拒绝 none 时，把 effort 删掉（等价于不指定，
// 上游自己选默认档），比硬塞 "low" 更贴近「用户没表达偏好」。
//
// 只作用于已知拒绝 none 的模型前缀，其它模型原样透传。

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
	"strings"
)

// openAIEffortNoneRejectingModels 是不接受 reasoning.effort="none" 的模型前缀。
var openAIEffortNoneRejectingModels = []string{
	// 实测：gpt-6 / 6.1-sol / 6.2 / 6.3 都拒绝 "none"，只接受 low 及以上。
	// 统一按 "gpt-6" 前缀处理，5.x 等其他系列不受影响。
	"gpt-6",
}

func openAIModelRejectsEffortNone(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, p := range openAIEffortNoneRejectingModels {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}

// normalizeReasoningEffortNone 在模型不接受 "none" 时移除 reasoning.effort。
// 返回 (新 body, 是否变更)。
func normalizeReasoningEffortNone(body []byte) ([]byte, bool) {
	if len(body) == 0 || !bytes.Contains(body, []byte(`"reasoning"`)) {
		return body, false
	}

	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		return body, false // fail-open
	}

	model, _ := req["model"].(string)
	if !openAIModelRejectsEffortNone(model) {
		return body, false
	}

	reasoning, ok := req["reasoning"].(map[string]any)
	if !ok || len(reasoning) == 0 {
		return body, false
	}
	effort, has := reasoning["effort"]
	if !has {
		return body, false
	}
	if s, _ := effort.(string); !strings.EqualFold(strings.TrimSpace(s), "none") {
		return body, false
	}

	delete(reasoning, "effort")
	if len(reasoning) == 0 {
		delete(req, "reasoning")
	}

	normalized, err := marshalOpenAIUpstreamJSON(req)
	if err != nil {
		return body, false
	}
	slog.Warn("openai_reasoning_effort_none_dropped",
		"model", model,
		"body_bytes_before", len(body),
		"body_bytes_after", len(normalized),
	)
	return normalized, true
}

// openAIForcedReasoningEffort 返回指定模型前缀被强制使用的 effort 档位。
// 通过环境变量配置，例如：
//
//	GATEWAY_REASONING_FORCE_EFFORT=gpt-6.3:medium
//
// 语义：命中前缀的模型，网关无条件把 reasoning.effort 改写为该值。
// 用途：客户端（Codex App 内置 CLI）模型清单里没有新模型，会固定发 none/minimal，
// 导致推理强度被压到最低。这个开关让网关侧指定档位，等客户端跟进后置空即可。
func openAIForcedReasoningEffort(model string) string {
	raw := strings.TrimSpace(os.Getenv("GATEWAY_REASONING_FORCE_EFFORT"))
	if raw == "" {
		return ""
	}
	m := strings.ToLower(strings.TrimSpace(model))
	for _, rule := range strings.Split(raw, ",") {
		rule = strings.TrimSpace(rule)
		if rule == "" {
			continue
		}
		parts := strings.SplitN(rule, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prefix := strings.ToLower(strings.TrimSpace(parts[0]))
		effort := strings.TrimSpace(parts[1])
		if prefix == "" || effort == "" {
			continue
		}
		if strings.HasPrefix(m, prefix) {
			return effort
		}
	}
	return ""
}

// resolveReasoningEffortTarget 决定这次请求最终应该用的 effort；返回空串表示不改。
// 优先级：网关强制档位 > 模型拒绝 none 时的兜底。
func resolveReasoningEffortTarget(model, current string) string {
	if forced := openAIForcedReasoningEffort(model); forced != "" {
		return forced
	}
	if openAIModelRejectsEffortNone(model) {
		switch strings.ToLower(strings.TrimSpace(current)) {
		case "none", "minimal", "":
			return "low"
		}
	}
	return ""
}

// NormalizeReasoningEffortForUpstream 是入口层的统一改写：按模型能力与网关配置
// 把 reasoning.effort 调整到上游可接受的值。供 handler 在读完 body 后立即调用，
// 确保所有下游路径（透传/转发/兼容桥接）看到的都是合法值。
func NormalizeReasoningEffortForUpstream(body []byte) []byte {
	if len(body) == 0 {
		return body
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		return body
	}
	current := strings.TrimSpace(gjson.GetBytes(body, "reasoning.effort").String())
	target := resolveReasoningEffortTarget(model, current)
	if target == "" || strings.EqualFold(current, target) {
		return body
	}
	patched, err := sjson.SetBytes(body, "reasoning.effort", target)
	if err != nil {
		return body
	}
	return patched
}

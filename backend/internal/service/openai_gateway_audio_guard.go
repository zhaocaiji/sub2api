package service

// 上游 OpenAI / Codex 后端不支持音频输入。一旦会话历史里混进一段 input_audio，
// 之后每一轮请求都会带着它重发，于是整轮 400：
//
//	{"code":"audio_input_unavailable","message":"Audio input is not available.","param":"input"}
//
// 表现就是「会话被锁死」：连纯文字消息也永远 400。
//
// 这里在网关层把 input_audio part 换成一条文本说明，既不丢「有过音频」这个事实，
// 也让后续请求能继续。与图片补丁同构：fail-open，解析失败就原样透传。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
)

const openAIAudioGuardEnabled = true

// audioInputNoticeText 是替换掉的音频 part 的说明文案。
// 保留 format/大小，方便模型/用户判断要不要重新提供。
func audioInputNoticeText(format string, approxBytes int) string {
	var b strings.Builder
	b.WriteString("[音频输入已省略] 上游模型接口不支持音频输入(audio_input_unavailable)，")
	b.WriteString("网关已自动移除该段音频以免整个会话被卡死。")
	if format != "" {
		b.WriteString(" 原格式: ")
		b.WriteString(format)
		b.WriteString(";")
	}
	if approxBytes > 0 {
		b.WriteString(fmt.Sprintf(" 约 %d 字节;", approxBytes))
	}
	b.WriteString(" 如需按其内容判断，请让用户补充文字描述，或改用工具处理音频。")
	return b.String()
}

// stripUnsupportedAudioInputsInOpenAIBody 把请求体里的 input_audio 内容块替换为文本说明。
// 返回 (新 body, 移除的音频块数, error)。
func stripUnsupportedAudioInputsInOpenAIBody(body []byte) ([]byte, int, error) {
	if !openAIAudioGuardEnabled {
		return body, 0, nil
	}
	if len(body) == 0 || !bytes.Contains(body, []byte("input_audio")) {
		return body, 0, nil
	}

	var reqBody map[string]any
	if err := json.Unmarshal(body, &reqBody); err != nil {
		// fail-open：解析不了就当没有音频，交给上游判断
		return body, 0, nil
	}

	removed := stripAudioFromOpenAIInput(reqBody["input"])
	if removed == 0 {
		return body, 0, nil
	}

	normalized, err := marshalOpenAIUpstreamJSON(reqBody)
	if err != nil {
		return body, 0, fmt.Errorf("serialize audio-stripped body: %w", err)
	}
	slog.Warn("openai_input_audio_stripped",
		"removed_parts", removed,
		"body_bytes_before", len(body),
		"body_bytes_after", len(normalized),
	)
	return normalized, removed, nil
}

// stripAudioFromOpenAIInput 处理 input 数组里的音频 part。
// 同时覆盖两种位置：
//   - message.content 里的 {"type":"input_audio","input_audio":{...}}
//   - function_call_output.output 里的同形 part
func stripAudioFromOpenAIInput(input any) int {
	items, ok := input.([]any)
	if !ok {
		return 0
	}
	total := 0
	for _, item := range items {
		itemMap, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if parts, ok := itemMap["content"].([]any); ok {
			if n, replaced := replaceAudioParts(parts); n > 0 {
				itemMap["content"] = replaced
				total += n
			}
		}
		if parts, ok := itemMap["output"].([]any); ok {
			if n, replaced := replaceAudioParts(parts); n > 0 {
				itemMap["output"] = replaced
				total += n
			}
		}
	}
	return total
}

// replaceAudioParts 返回被替换的音频块数和新的 parts 切片。
func replaceAudioParts(parts []any) (int, []any) {
	removed := 0
	changed := false
	out := make([]any, 0, len(parts))
	for _, part := range parts {
		partMap, ok := part.(map[string]any)
		if !ok {
			out = append(out, part)
			continue
		}
		if !isAudioPart(partMap) {
			out = append(out, part)
			continue
		}
		out = append(out, audioNoticePart(partMap))
		removed++
		changed = true
	}
	if !changed {
		return 0, parts
	}
	return removed, out
}

func isAudioPart(part map[string]any) bool {
	if t, _ := part["type"].(string); t == "input_audio" || t == "audio" || t == "audio_url" {
		return true
	}
	_, hasAudio := part["input_audio"]
	return hasAudio
}

func audioNoticePart(part map[string]any) map[string]any {
	format := ""
	approx := 0
	if raw, ok := part["input_audio"].(map[string]any); ok {
		if f, ok := raw["format"].(string); ok {
			format = f
		}
		if data, ok := raw["data"].(string); ok {
			approx = len(data) * 3 / 4 // base64 -> 原始字节的粗略换算
		}
	}
	return map[string]any{
		"type": "input_text",
		"text": audioInputNoticeText(format, approx),
	}
}

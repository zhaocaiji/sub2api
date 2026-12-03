package service

import (
	"encoding/json"
	"testing"
)

func TestStripAudioFromMessageContent(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-6.2-sol",
		"input": [
			{"type":"message","role":"user","content":[
				{"type":"input_text","text":"听一下这段"},
				{"type":"input_audio","input_audio":{"data":"AAAA","format":"mp3"}}
			]}
		]
	}`)

	out, removed, err := stripUnsupportedAudioInputsInOpenAIBody(raw)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d, want 1", removed)
	}

	var body map[string]any
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatalf("unmarshal out: %v", err)
	}
	input := body["input"].([]any)
	parts := input[0].(map[string]any)["content"].([]any)
	if len(parts) != 2 {
		t.Fatalf("parts=%d, want 2 (text kept + notice)", len(parts))
	}
	p1 := parts[1].(map[string]any)
	if p1["type"] != "input_text" {
		t.Fatalf("replacement type=%v, want input_text", p1["type"])
	}
	if txt, _ := p1["text"].(string); txt == "" || !contains(txt, "音频") {
		t.Fatalf("notice text 不合理: %q", txt)
	}
}

func TestStripAudioFromFunctionCallOutput(t *testing.T) {
	raw := []byte(`{
		"input": [
			{"type":"function_call_output","call_id":"c1","output":[
				{"type":"input_audio","input_audio":{"data":"BBBB","format":"wav"}}
			]}
		]
	}`)

	out, removed, err := stripUnsupportedAudioInputsInOpenAIBody(raw)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed=%d, want 1", removed)
	}
	if contains(string(out), `"input_audio"`) {
		t.Fatalf("输出里仍然有 input_audio: %s", string(out))
	}
}

func TestStripAudioNoopWhenNoAudio(t *testing.T) {
	raw := []byte(`{"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]}]}`)
	out, removed, err := stripUnsupportedAudioInputsInOpenAIBody(raw)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if removed != 0 {
		t.Fatalf("removed=%d, want 0", removed)
	}
	if string(out) != string(raw) {
		t.Fatalf("无音频时不应改动 body")
	}
}

func TestStripAudioFailOpenOnBadJSON(t *testing.T) {
	raw := []byte(`{"input": not json`)
	out, removed, err := stripUnsupportedAudioInputsInOpenAIBody(raw)
	if err != nil {
		t.Fatalf("err 应为 nil(fail-open): %v", err)
	}
	if removed != 0 {
		t.Fatalf("removed=%d, want 0", removed)
	}
	if string(out) != string(raw) {
		t.Fatalf("坏 JSON 应原样返回")
	}
}

func TestStripAudioKeepsTextTurn(t *testing.T) {
	// 模拟「历史里带音频」的后续纯文字轮次：音频仍会随历史重发，必须被清掉
	raw := []byte(`{
		"input": [
			{"type":"message","role":"user","content":[
				{"type":"input_text","text":"继续"},
				{"type":"input_audio","input_audio":{"data":"CCCC","format":"mp3"}}
			]},
			{"type":"message","role":"user","content":[{"type":"input_text","text":"现在只说文字"}]}
		]
	}`)
	out, removed, err := stripUnsupportedAudioInputsInOpenAIBody(raw)
	if err != nil || removed != 1 {
		t.Fatalf("removed=%d err=%v", removed, err)
	}
	if contains(string(out), `"input_audio"`) {
		t.Fatalf("仍含 input_audio")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

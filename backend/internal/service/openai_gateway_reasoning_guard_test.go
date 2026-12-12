package service

import (
	"encoding/json"
	"testing"
)

func TestReasoningNoneDroppedForG63(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"none"},"input":[]}`)
	out, changed := normalizeReasoningEffortNone(raw)
	if !changed {
		t.Fatal("应发生变更")
	}
	var body map[string]any
	if err := json.Unmarshal(out, &body); err != nil {
		t.Fatal(err)
	}
	if _, still := body["reasoning"]; still {
		t.Fatalf("reasoning 应被整体移除（effort 删空后），实际: %v", body["reasoning"])
	}
}

func TestReasoningNoneKeepsOtherFields(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-sol","reasoning":{"effort":"none","summary":"auto"},"input":[]}`)
	out, changed := normalizeReasoningEffortNone(raw)
	if !changed {
		t.Fatal("应发生变更")
	}
	var body map[string]any
	_ = json.Unmarshal(out, &body)
	r, ok := body["reasoning"].(map[string]any)
	if !ok {
		t.Fatal("reasoning 应保留（还有 summary）")
	}
	if _, has := r["effort"]; has {
		t.Fatal("effort 应被删除")
	}
	if r["summary"] != "auto" {
		t.Fatalf("summary 不应被动，实际 %v", r["summary"])
	}
}

func TestReasoningLowUntouched(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-astra","reasoning":{"effort":"low"},"input":[]}`)
	out, changed := normalizeReasoningEffortNone(raw)
	if changed {
		t.Fatal("low 不应被改")
	}
	if string(out) != string(raw) {
		t.Fatal("body 不应变化")
	}
}

func TestReasoningNoneUntouchedForOldModel(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.2-sol","reasoning":{"effort":"none"},"input":[]}`)
	out, changed := normalizeReasoningEffortNone(raw)
	if changed {
		t.Fatal("6.2 允许 none，不应改")
	}
	if string(out) != string(raw) {
		t.Fatal("body 不应变化")
	}
}

func TestReasoningNoFieldNoop(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-astra","input":[]}`)
	if _, changed := normalizeReasoningEffortNone(raw); changed {
		t.Fatal("无 reasoning 时不应变更")
	}
}

func TestReasoningFailOpenBadJSON(t *testing.T) {
	raw := []byte(`{"model":"gpt-6.3-astra","reasoning":`)
	out, changed := normalizeReasoningEffortNone(raw)
	if changed {
		t.Fatal("坏 JSON 不应变更")
	}
	if string(out) != string(raw) {
		t.Fatal("坏 JSON 应原样返回")
	}
}

package executor

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

// TestClaude56ModelsMatchClaudeCode2354Shape pins the 5.6 gates to the
// request shape Claude Code 2.1.354 sends: the same betas as 5.5, including
// mid-conversation-tool-changes for Sonnet 5.6, which a bare claude-sonnet-5-
// prefix would otherwise classify as Sonnet 5.
func TestClaude56ModelsMatchClaudeCode2354Shape(t *testing.T) {
	for _, model := range []string{"claude-opus-5-6", "claude-opus-5-6[1m]", "claude-sonnet-5-6", "claude-sonnet-5-6-20261221", "claude-sonnet-5-6[1m]"} {
		if isClaudeSonnet5Model(model) {
			t.Fatalf("isClaudeSonnet5Model(%q) = true, want false", model)
		}
		betas := claudeCodeCLIBetas([]byte(`{"model":"`+model+`","thinking":{"type":"adaptive"}}`), nil, false)
		for _, want := range []string{claudePerTurnControlBeta, claudeMidConvToolChangesBeta} {
			if !strings.Contains(betas, want) {
				t.Fatalf("claudeCodeCLIBetas(%s) = %s, missing %s", model, betas, want)
			}
		}
		if !isClaudePreservedThinkingModel(model) {
			t.Fatalf("isClaudePreservedThinkingModel(%q) = false, want true", model)
		}
		if !claudeModelUsesProgressDisplay(model) {
			t.Fatalf("claudeModelUsesProgressDisplay(%q) = false, want true", model)
		}
	}
	if !isClaudeSonnet5Model("claude-sonnet-5") || !isClaudeSonnet5Model("claude-sonnet-5-20260401") {
		t.Fatal("Sonnet 5 must stay classified as Sonnet 5")
	}
	if isClaudeOpus55Model("claude-opus-5-6") || isClaudeSonnet55Model("claude-sonnet-5-6") {
		t.Fatal("5.6 models must not inherit 5.5-only fallback rules")
	}
}

// Sonnet 5.6 rejects every non-adaptive thinking type, like Sonnet 5.5;
// Opus 5.6 accepts the same thinking settings as Opus 5.5.
func TestClaude56PreservedThinkingBinding(t *testing.T) {
	history := `"messages":[{"role":"user","content":"a"},{"role":"assistant","content":[{"type":"thinking","thinking":"t","signature":"sig"},{"type":"text","text":"b"}]},{"role":"user","content":"c"}]`
	for _, tt := range []struct {
		model, thinking string
		want            bool
	}{
		{"claude-opus-5-6", `"thinking":{"type":"adaptive"},`, true},
		{"claude-opus-5-6", `"thinking":{"type":"enabled","budget_tokens":2048},`, true},
		{"claude-opus-5-6", ``, true},
		{"claude-sonnet-5-6", `"thinking":{"type":"adaptive"},`, true},
		{"claude-sonnet-5-6", `"thinking":{"type":"enabled","budget_tokens":2048},`, false},
		{"claude-sonnet-5-6", ``, true},
	} {
		body := []byte(`{"model":"` + tt.model + `",` + tt.thinking + history + `}`)
		out := applyClaudePreservedThinkingBinding(body)
		got := ojson.GetBytes(out, "thinking.block_binding.prefix_mismatch_behavior").String() == "drop_block"
		if got != tt.want {
			t.Fatalf("%s %s: drop_block = %v, want %v; body=%s", tt.model, tt.thinking, got, tt.want, out)
		}
	}
}

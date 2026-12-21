package grid

import "testing"

func TestSemanticPromptCombine(t *testing.T) {
	cases := []struct {
		dst, src, want SemanticPrompt
	}{
		{SemanticPromptNone, SemanticPromptNone, SemanticPromptNone},
		{SemanticPromptNone, SemanticPromptPrompt, SemanticPromptPrompt},
		{SemanticPromptNone, SemanticPromptContinuation, SemanticPromptContinuation},
		{SemanticPromptPrompt, SemanticPromptNone, SemanticPromptPrompt},
		{SemanticPromptPrompt, SemanticPromptPrompt, SemanticPromptPrompt},
		{SemanticPromptPrompt, SemanticPromptContinuation, SemanticPromptPrompt},
		{SemanticPromptContinuation, SemanticPromptNone, SemanticPromptContinuation},
		{SemanticPromptContinuation, SemanticPromptPrompt, SemanticPromptPrompt},
		{SemanticPromptContinuation, SemanticPromptContinuation, SemanticPromptContinuation},
	}
	for _, c := range cases {
		if got := c.dst.Combine(c.src); got != c.want {
			t.Fatalf("%v.Combine(%v) = %v, want %v", c.dst, c.src, got, c.want)
		}
		if got := c.src.Combine(c.dst); got != c.want {
			t.Fatalf("%v.Combine(%v) = %v, want %v (order independent)", c.src, c.dst, got, c.want)
		}
	}
}

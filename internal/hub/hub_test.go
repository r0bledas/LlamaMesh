package hub

import (
	"strings"
	"testing"
)

func TestStripYamlFrontmatter(t *testing.T) {
	raw := "---\nlicense: apache-2.0\ntags:\n- gguf\n---\n\n# Qwen2.5\n\nFast local model."
	got := StripYamlFrontmatter(raw)
	if !strings.HasPrefix(got, "# Qwen2.5") {
		t.Fatalf("expected frontmatter stripped, got %q", got)
	}
	plain := "# Plain README\nNo frontmatter here."
	if StripYamlFrontmatter(plain) != plain {
		t.Fatalf("expected plain markdown untouched")
	}
}

func TestInferCapabilities(t *testing.T) {
	caps := InferCapabilities("Qwen/Qwen2.5-Coder-7B-Instruct-GGUF", []string{"code", "tool-use"}, "text-generation", "")
	joined := strings.Join(caps, ",")
	if !strings.Contains(joined, "CODING") || !strings.Contains(joined, "TOOLS") {
		t.Fatalf("expected CODING and TOOLS capabilities, got %v", caps)
	}
	moeCaps := InferCapabilities("Qwen/Qwen4-35B-A3B-Thinking-GGUF", nil, "text-generation", "")
	joinedMoe := strings.Join(moeCaps, ",")
	if !strings.Contains(joinedMoe, "MOE") || !strings.Contains(joinedMoe, "REASONING") {
		t.Fatalf("expected MOE and REASONING capabilities, got %v", moeCaps)
	}
}

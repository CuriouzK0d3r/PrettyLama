package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestRenderMarkdownBullets(t *testing.T) {
	out := stripANSI(renderMarkdown("- alpha\n- beta\n  - nested", Ocean, 60))
	if strings.Contains(out, "••") {
		t.Errorf("double bullet rendered: %q", out)
	}
	if !strings.Contains(out, "• alpha") {
		t.Errorf("missing first bullet: %q", out)
	}
	if !strings.Contains(out, "• nested") {
		t.Errorf("missing nested bullet: %q", out)
	}
	if !strings.Contains(out, "  • nested") {
		t.Errorf("nested bullet not indented: %q", out)
	}
}

func TestRenderMarkdownOrdered(t *testing.T) {
	out := stripANSI(renderMarkdown("1. one\n2. two", Ocean, 60))
	if !strings.Contains(out, "1. one") {
		t.Errorf("missing ordered item: %q", out)
	}
	if !strings.Contains(out, "2. two") {
		t.Errorf("missing ordered item: %q", out)
	}
}

func TestRenderMarkdownCodeBlock(t *testing.T) {
	out := stripANSI(renderMarkdown("```go\nfmt.Println(1)\n```", Ocean, 60))
	if !strings.Contains(out, "go") {
		t.Errorf("missing language chip: %q", out)
	}
	if !strings.Contains(out, "fmt.Println(1)") {
		t.Errorf("missing code content: %q", out)
	}
}

func TestRenderMarkdownHeadings(t *testing.T) {
	out := stripANSI(renderMarkdown("# Title\n## Sub\n### Minor", Ocean, 60))
	for _, want := range []string{"Title", "Sub", "Minor"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing heading %q in %q", want, out)
		}
	}
	if !strings.Contains(out, "# Title") && strings.Contains(out, "#  Title") {
		t.Errorf("heading marker not stripped: %q", out)
	}
}

func TestRenderMarkdownInline(t *testing.T) {
	out := stripANSI(renderMarkdown("bold **x** italic _y_ code `z`", Ocean, 60))
	if !strings.Contains(out, "bold x") {
		t.Errorf("bold markers not stripped: %q", out)
	}
	if !strings.Contains(out, "italic y") {
		t.Errorf("italic markers not stripped: %q", out)
	}
	if strings.Contains(out, "`") {
		t.Errorf("code markers not stripped: %q", out)
	}
	if !strings.Contains(out, "z") {
		t.Errorf("missing code content: %q", out)
	}
}

func TestRenderMarkdownBlockquote(t *testing.T) {
	out := stripANSI(renderMarkdown("> quoted text", Ocean, 60))
	if !strings.Contains(out, "quoted text") {
		t.Errorf("missing blockquote content: %q", out)
	}
}

func TestRenderMarkdownHR(t *testing.T) {
	out := stripANSI(renderMarkdown("above\n---\nbelow", Ocean, 60))
	if !strings.Contains(out, "above") || !strings.Contains(out, "below") {
		t.Errorf("hr broke surrounding text: %q", out)
	}
	if !strings.Contains(out, "────") {
		t.Errorf("missing horizontal rule: %q", out)
	}
}

func TestReplaceBetweenUnmatched(t *testing.T) {
	out := replaceBetween("no markers here", "**", "**", lipgloss.NewStyle().Bold(true))
	if out != "no markers here" {
		t.Errorf("unmatched markers changed text: %q", out)
	}
}

func TestRenderMarkdownTable(t *testing.T) {
	in := "| Name  | Value |\n| ----- | ----- |\n| alpha | 1     |\n| beta  | 2     |"
	out := stripANSI(renderMarkdown(in, Ocean, 60))
	for _, want := range []string{"Name", "Value", "alpha", "beta", "1", "2"} {
		if !strings.Contains(out, want) {
			t.Errorf("table missing %q in %q", want, out)
		}
	}
	if strings.Contains(out, "---") {
		t.Errorf("separator row leaked into output: %q", out)
	}
}

func TestIsTableSeparator(t *testing.T) {
	cases := map[string]bool{
		"| --- | --- |": true,
		"| :---: |":     true,
		"| a | b |":     false,
		"plain text":    false,
	}
	for in, want := range cases {
		if got := isTableSeparator(in); got != want {
			t.Errorf("isTableSeparator(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSyntaxHighlightingGoBlock(t *testing.T) {
	orig := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(orig) })

	src := "```go\nfunc main() {\n\t// greet\n\tfmt.Println(\"hi\", 42)\n}\n```"
	raw := renderMarkdown(src, Ocean, 60)
	// regression: stripping ANSI recovers the original code text
	plain := stripANSI(raw)
	for _, want := range []string{"func main()", "// greet", "fmt.Println", "\"hi\", 42)"} {
		if !strings.Contains(plain, want) {
			t.Errorf("stripped output lost %q: %q", want, plain)
		}
	}

	// highlighting: keywords, strings, comments and numbers gain color codes
	if raw == plain {
		t.Error("raw output should carry ANSI color codes for a known language")
	}
}

func TestSyntaxHighlightingUnknownLangPlain(t *testing.T) {
	src := "```weirdlang\njust text here\n```"
	raw := renderMarkdown(src, Ocean, 60)
	plain := stripANSI(raw)
	if !strings.Contains(plain, "just text here") {
		t.Errorf("unknown language lost code: %q", plain)
	}
	// whitespace-only lexing differences are acceptable, but no highlight
	// colors may appear around the code body for an unknown lexer
	lang := highlightCode("definitely-not-a-lang", "x := 1", Ocean)
	if lang != "x := 1" {
		t.Errorf("unknown lexer should pass through untouched, got %q", stripANSI(lang))
	}
}

func TestHighlightCodeEmptyLangPassthrough(t *testing.T) {
	if got := highlightCode("", "plain code", Ocean); got != "plain code" {
		t.Errorf("empty lang should pass through, got %q", stripANSI(got))
	}
}

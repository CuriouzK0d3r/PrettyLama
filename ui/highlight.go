package ui

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/charmbracelet/lipgloss"
)

// highlightCode lexes code with the chroma lexer for lang and maps token
// types onto the theme palette. An empty or unknown language returns the
// input unchanged (plain path). Colors: Keyword → Primary, String →
// Secondary, Comment → Subtle, Number → Accent, FunctionName → Primary
// bold, everything else keeps the block's Foreground.
func highlightCode(lang, code string, t Theme) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return code
	}
	lexer := lexers.Get(lang)
	if lexer == nil {
		return code
	}
	lexer = chroma.Coalesce(lexer)

	base := lipgloss.NewStyle().Foreground(t.Foreground)
	keyword := lipgloss.NewStyle().Foreground(t.Primary).Bold(true)
	strStyle := lipgloss.NewStyle().Foreground(t.Secondary)
	comment := lipgloss.NewStyle().Foreground(t.Subtle).Italic(true)
	number := lipgloss.NewStyle().Foreground(t.Accent)
	fnName := lipgloss.NewStyle().Foreground(t.Primary).Bold(true)

	var sb strings.Builder
	it, err := lexer.Tokenise(nil, code)
	if err != nil {
		return code
	}
	for _, tok := range it.Tokens() {
		text := tok.Value
		if text == "" {
			continue
		}
		if strings.TrimSpace(text) == "" {
			sb.WriteString(text)
			continue
		}

		var style lipgloss.Style
		switch {
		case tok.Type == chroma.Comment || tok.Type.InCategory(chroma.Comment):
			style = comment
		case tok.Type == chroma.Keyword || tok.Type.InCategory(chroma.Keyword):
			style = keyword
		case tok.Type == chroma.LiteralString || tok.Type.InSubCategory(chroma.LiteralString):
			style = strStyle
		case tok.Type == chroma.LiteralNumber || tok.Type.InSubCategory(chroma.LiteralNumber):
			style = number
		case tok.Type == chroma.NameFunction || tok.Type.InSubCategory(chroma.NameFunction):
			style = fnName
		default:
			style = base
		}

		// A token may span several lines (e.g. block comments): style each
		// line's visible part, keeping newlines themselves unstyled.
		for {
			idx := strings.IndexByte(text, '\n')
			if idx < 0 {
				if text != "" {
					sb.WriteString(style.Render(text))
				}
				break
			}
			if idx > 0 {
				sb.WriteString(style.Render(text[:idx]))
			}
			sb.WriteString("\n")
			text = text[idx+1:]
		}
	}
	return sb.String()
}

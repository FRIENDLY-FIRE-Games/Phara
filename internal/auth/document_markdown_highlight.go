package auth

import (
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const defaultDocumentHighlight = "#f6d675"

var kindMarkdownHighlight = ast.NewNodeKind("PharaHighlight")

type markdownHighlightNode struct{ ast.BaseInline }

func (n *markdownHighlightNode) Kind() ast.NodeKind { return kindMarkdownHighlight }
func (n *markdownHighlightNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, nil, nil)
}

type highlightDelimiter struct{}

func (*highlightDelimiter) IsDelimiter(b byte) bool { return b == '=' }
func (*highlightDelimiter) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char && opener.OriginalLength == 2 && closer.OriginalLength == 2
}
func (*highlightDelimiter) OnMatch(_ int) ast.Node { return &markdownHighlightNode{} }

var highlightProcessor = &highlightDelimiter{}

type markdownHighlightParser struct{}

func (*markdownHighlightParser) Trigger() []byte { return []byte{'='} }
func (*markdownHighlightParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, segment := block.PeekLine()
	node := parser.ScanDelimiter(line, before, 2, highlightProcessor)
	if node == nil || node.OriginalLength != 2 || before == '=' {
		return nil
	}
	node.Segment = segment.WithStop(segment.Start + node.OriginalLength)
	block.Advance(node.OriginalLength)
	pc.PushDelimiter(node)
	return node
}
func (*markdownHighlightParser) CloseBlock(ast.Node, parser.Context) {}

// Parsing only: HTML is never rendered from untrusted Markdown. The editor
// projects canonical JSON after strict document validation.
type documentHighlightExtension struct{}

func (*documentHighlightExtension) Extend(m goldmark.Markdown) {
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(&markdownHighlightParser{}, 500)))
}

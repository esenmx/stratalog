// Package tree parses JSON into a foldable tree that keeps object key order
// and scalar literals as sent while sanitizing terminal control bytes.
package tree

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/esenmx/stratalog/tools/strata/termsafe"
)

// Kind classifies a [Node].
type Kind int

// Node kinds.
const (
	Object Kind = iota
	Array
	Scalar
)

// container is the syntax of a JSON object or array.
type container struct{ open, close, one, many string }

var containers = [...]container{
	Object: {"{", "}", "key", "keys"},
	Array:  {"[", "]", "item", "items"},
}

// count is "1 key", "3 items" and so on.
func (c container) count(n int) string {
	if n == 1 {
		return "1 " + c.one
	}
	return strconv.Itoa(n) + " " + c.many
}

// defaultKeepKeys mirrors stratalog's ElisionConfig.keepKeys:
// vital identifier/status keys surfaced on collapsed rows.
var defaultKeepKeys = []string{"id", "uuid", "guid", "name", "slug", "status", "state", "code", "type", "kind"}

// Node is one JSON value. Key is its terminal-safe object key (RawKey holds
// the original decoded key); array elements and the root have none.
type Node struct {
	Key      string
	RawKey   string
	Kind     Kind
	Literal  string   // Scalar only: terminal-safe JSON literal, strings quoted
	Raw      string   // String scalar only: decoded string value
	Lines    []string // Multi-line string scalar only: sanitized lines (len > 1)
	IsString bool
	Children []*Node
	Open     bool
}

// Row is one visible line of a tree: a node at an indentation depth.
type Row struct {
	Node  *Node
	Depth int
}

// Parse builds the tree for raw. The root is open; every node below starts
// closed.
func Parse(raw []byte) (*Node, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw),
		jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	root, err := parseValue(dec, "")
	if err != nil {
		return nil, fmt.Errorf("tree: %w", err)
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return nil, errors.New("tree: trailing data after JSON value")
	}
	root.Open = true
	return root, nil
}

func parseValue(dec *jsontext.Decoder, rawKey string) (*Node, error) {
	n := &Node{Key: termsafe.Inline(rawKey), RawKey: rawKey, Kind: Scalar}
	if k := dec.PeekKind(); k == '{' || k == '[' {
		end := jsontext.Kind(']')
		n.Kind = Array
		if k == '{' {
			n.Kind, end = Object, '}'
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		// PeekKind is 0 on error; the next read surfaces it.
		for dec.PeekKind() != end {
			var key string
			if n.Kind == Object {
				tok, err := dec.ReadToken()
				if err != nil {
					return nil, err
				}
				key = tok.String()
			}
			child, err := parseValue(dec, key)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		return n, nil
	}
	v, err := dec.ReadValue()
	if err != nil {
		return nil, err
	}
	if v.Kind() != '"' {
		n.Literal = termsafe.Inline(string(v))
		return n, nil
	}
	s, _ := jsontext.AppendUnquote(nil, v) // invalid UTF-8 becomes U+FFFD; the error only reports it
	n.Raw, n.IsString, n.Literal = string(s), true, quote(string(s))
	if trimmed := strings.TrimSuffix(n.Raw, "\n"); strings.Contains(trimmed, "\n") {
		for l := range strings.SplitSeq(trimmed, "\n") {
			n.Lines = append(n.Lines, termsafe.Line(strings.TrimSuffix(l, "\r")))
		}
	}
	return n, nil
}

// quote re-encodes s as a JSON string, leaving <, > and & unescaped while
// escaping DEL, C1 controls, and Unicode line separators as \uXXXX so the
// literal is both valid JSON and safe to write to a terminal.
func quote(s string) string {
	b, _ := jsontext.AppendQuote(nil, s) // invalid UTF-8 becomes U+FFFD; the error only reports it
	encoded := string(b)
	if !strings.ContainsFunc(encoded, termsafe.IsControl) {
		return encoded
	}
	var out strings.Builder
	out.Grow(len(encoded) + 8)
	for _, c := range encoded {
		if termsafe.IsControl(c) {
			fmt.Fprintf(&out, `\u%04x`, c)
		} else {
			out.WriteRune(c)
		}
	}
	return out.String()
}

// Rows lists the visible descendants of n depth-first: its children at
// depth 0 when n is open, and recursively the children of every open node.
// n itself is not a row.
func (n *Node) Rows() []Row {
	var rows []Row
	n.appendRows(&rows, 0)
	return rows
}

func (n *Node) appendRows(rows *[]Row, depth int) {
	if !n.Open {
		return
	}
	for _, c := range n.Children {
		*rows = append(*rows, Row{Node: c, Depth: depth})
		c.appendRows(rows, depth+1)
	}
}

// Foldable reports whether n has children or multi-line string content to open.
func (n *Node) Foldable() bool {
	return (n.Kind != Scalar && len(n.Children) > 0) || len(n.Lines) > 1
}

// Summary is n's value as one closed line: `{…} N keys`, `[…] N items`,
// `{}`/`[]` when empty, or a scalar's literal.
func (n *Node) Summary() string {
	if n.Kind == Scalar {
		return n.Literal
	}
	c := containers[n.Kind]
	if len(n.Children) == 0 {
		return c.open + c.close
	}
	return c.open + "…" + c.close + " " + c.count(len(n.Children))
}

// SetOpenAll opens or closes n and every node below it.
func (n *Node) SetOpenAll(open bool) {
	n.Open = open
	for _, c := range n.Children {
		c.SetOpenAll(open)
	}
}

// PrettyJSON formats n and its descendants as 2-space-indented valid JSON,
// preserving object key order and exact number literals.
func (n *Node) PrettyJSON() string {
	var b strings.Builder
	n.writeJSON(&b, 0)
	return b.String()
}

func (n *Node) writeJSON(b *strings.Builder, depth int) {
	switch {
	case n.IsString:
		b.WriteString(quote(n.Raw))
		return
	case n.Kind == Scalar:
		b.WriteString(n.Literal)
		return
	}
	c := containers[n.Kind]
	if len(n.Children) == 0 {
		b.WriteString(c.open + c.close)
		return
	}
	b.WriteString(c.open + "\n")
	indent := strings.Repeat("  ", depth+1)
	for i, child := range n.Children {
		b.WriteString(indent)
		if n.Kind == Object {
			b.WriteString(quote(child.RawKey) + ": ")
		}
		child.writeJSON(b, depth+1)
		if i+1 < len(n.Children) {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString(strings.Repeat("  ", depth) + c.close)
}

// CopyText returns the clipboard payload for n: unquoted raw text for string
// scalars, the literal for other scalars, and indented JSON for containers.
func (n *Node) CopyText() string {
	if n.Kind == Scalar {
		if n.IsString {
			return n.Raw
		}
		return n.Literal
	}
	return n.PrettyJSON()
}

// VitalPreview builds a compact one-line summary for a collapsed row: up to 3
// keepKeys hits (top-level or one object level down) followed by the
// top-level field/item count.
func (n *Node) VitalPreview() string {
	switch n.Kind {
	case Object:
		if len(n.Children) == 0 {
			return ""
		}
		const maxHits = 3
		const maxChars = 32
		var parts []string
		addHit := func(c *Node) {
			if len(parts) >= maxHits || !slices.Contains(defaultKeepKeys, c.RawKey) {
				return
			}
			var val string
			switch {
			case c.Kind != Scalar:
				val = c.Summary()
			case c.IsString:
				val = clipRunes(termsafe.Inline(c.Raw), maxChars)
			default:
				val = clipRunes(c.Literal, maxChars)
			}
			parts = append(parts, c.Key+": "+val)
		}
		for _, c := range n.Children {
			addHit(c)
			if c.Kind == Object {
				for _, gc := range c.Children {
					addHit(gc)
				}
			}
			if len(parts) >= maxHits {
				break
			}
		}
		parts = append(parts, containers[Object].count(len(n.Children)))
		return strings.Join(parts, " · ")
	case Array:
		if len(n.Children) == 0 {
			return ""
		}
		return containers[Array].count(len(n.Children))
	default:
		return clipRunes(n.Literal, 32)
	}
}

func clipRunes(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return s
}

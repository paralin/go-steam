package keyvalues

import (
	"bytes"
	"strings"

	"github.com/pkg/errors"
)

// maxDepth bounds nesting, so hostile input cannot exhaust the stack.
const maxDepth = 64

// Parse decodes text KeyValues. It returns a root node with an empty key whose
// children are the document's top-level nodes. Input ends at its end or at
// its first NUL byte, which ends Steam's product info buffers. Keys may be
// quoted or bare; values may be quoted, bare or a braced block, and a
// bracketed platform conditional after either is skipped.
func Parse(data []byte) (*KeyValue, error) {
	// End the document at the NUL terminator Steam appends.
	if end := bytes.IndexByte(data, 0); end >= 0 {
		data = data[:end]
	}

	// Read top-level nodes until the input ends.
	p := &parser{data: data}
	root := &KeyValue{}
	if err := p.block(root, 0); err != nil {
		return nil, errors.Wrapf(err, "keyvalues at byte %d", p.pos)
	}
	return root, nil
}

// parser walks one document. pos is the offset of the next unread byte.
type parser struct {
	// data is the document without its NUL terminator.
	data []byte
	// pos is the offset of the next unread byte.
	pos int
}

// block reads nodes into parent until its closing brace, or until the end of
// input when depth is zero.
func (p *parser) block(parent *KeyValue, depth int) error {
	for {
		// End the block at its brace, or the root at the end of input.
		key, kind, err := p.token()
		if err != nil {
			return err
		}
		switch kind {
		case tokenEnd:
			if depth != 0 {
				return errors.New("unclosed block")
			}
			return nil
		case tokenClose:
			if depth == 0 {
				return errors.New("unexpected closing brace")
			}
			return nil
		case tokenOpen:
			return errors.New("block without a key")
		}

		// Read the key's value or nested block, skipping a conditional.
		node := &KeyValue{Key: key}
		value, kind, err := p.valueToken()
		if err != nil {
			return err
		}
		switch kind {
		case tokenString:
			node.Value = value
			p.skipConditional()
		case tokenOpen:
			if depth+1 > maxDepth {
				return errors.New("nested too deeply")
			}
			if err := p.block(node, depth+1); err != nil {
				return err
			}
		default:
			return errors.Errorf("key %q has no value", key)
		}
		parent.Children = append(parent.Children, node)
	}
}

// valueToken reads the token after a key, skipping a conditional between the
// key and its block.
func (p *parser) valueToken() (string, tokenKind, error) {
	p.skipConditional()
	return p.token()
}

// tokenKind names what token read.
type tokenKind int

const (
	// tokenEnd is the end of input.
	tokenEnd tokenKind = iota
	// tokenString is a quoted or bare string.
	tokenString
	// tokenOpen is an opening brace.
	tokenOpen
	// tokenClose is a closing brace.
	tokenClose
)

// token reads the next string or brace after whitespace and comments.
func (p *parser) token() (string, tokenKind, error) {
	// Skip what separates tokens.
	p.skipSpace()
	if p.pos >= len(p.data) {
		return "", tokenEnd, nil
	}

	// Read a brace, a quoted string or a bare string.
	switch c := p.data[p.pos]; c {
	case '{':
		p.pos++
		return "", tokenOpen, nil
	case '}':
		p.pos++
		return "", tokenClose, nil
	case '"':
		value, err := p.quoted()
		return value, tokenString, err
	default:
		start := p.pos
		for p.pos < len(p.data) && !isDelimiter(p.data[p.pos]) {
			p.pos++
		}
		return string(p.data[start:p.pos]), tokenString, nil
	}
}

// quoted reads a quoted string at pos, decoding the escapes \n, \t, \\ and
// \". Any other backslash stays as written.
func (p *parser) quoted() (string, error) {
	p.pos++
	var out strings.Builder
	for p.pos < len(p.data) {
		// Close the string at its unescaped quote.
		c := p.data[p.pos]
		p.pos++
		if c == '"' {
			return out.String(), nil
		}
		if c != '\\' || p.pos >= len(p.data) {
			out.WriteByte(c)
			continue
		}

		// Decode one escape.
		switch next := p.data[p.pos]; next {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case '\\', '"':
			out.WriteByte(next)
		default:
			out.WriteByte('\\')
			continue
		}
		p.pos++
	}
	return "", errors.New("unterminated string")
}

// skipSpace skips whitespace and line comments.
func (p *parser) skipSpace() {
	for p.pos < len(p.data) {
		switch c := p.data[p.pos]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.pos++
		case c == '/' && p.pos+1 < len(p.data) && p.data[p.pos+1] == '/':
			for p.pos < len(p.data) && p.data[p.pos] != '\n' {
				p.pos++
			}
		default:
			return
		}
	}
}

// skipConditional skips a bracketed platform conditional such as [$WIN32].
func (p *parser) skipConditional() {
	p.skipSpace()
	if p.pos >= len(p.data) || p.data[p.pos] != '[' {
		return
	}
	if end := bytes.IndexByte(p.data[p.pos:], ']'); end >= 0 {
		p.pos += end + 1
	}
}

// isDelimiter reports whether c ends a bare string.
func isDelimiter(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', '{', '}', '"':
		return true
	}
	return false
}

package frontmatter

import (
	"fmt"
	"regexp"
	"strings"
)

// Field is one top-level key to set. Value is a string or a []string.
type Field struct {
	Key   string
	Value any
}

// The JS yaml library quotes a plain string that matches one of these, so Emit does too.
var (
	// The JS yaml library double-quotes any string with a control character.
	controlChar = regexp.MustCompile(`[\x00-\x08\x0b-\x1f\x7f-\x9f]`)
	notPlain    = regexp.MustCompile("^[\\n\\t ,\\[\\]{}#&*!|>'\"%@`]|^[?-]$|^[?-][ \\t]|[\\n:][ \\t]|[ \\t]\\n|[\\n\\t ]#|[\\n\\t :]$")
	// Core schema values that a plain scalar would turn into null, a boolean, or a number.
	coreTags = []*regexp.Regexp{
		regexp.MustCompile(`^(?:~|[Nn]ull|NULL)?$`),
		regexp.MustCompile(`^(?:[Tt]rue|TRUE|[Ff]alse|FALSE)$`),
		regexp.MustCompile(`^0o[0-7]+$`),
		regexp.MustCompile(`^[-+]?[0-9]+$`),
		regexp.MustCompile(`^0x[0-9a-fA-F]+$`),
		regexp.MustCompile(`^(?:[-+]?\.(?:inf|Inf|INF)|\.nan|\.NaN|\.NAN)$`),
		regexp.MustCompile(`^[-+]?(?:\.[0-9]+|[0-9]+(?:\.[0-9]*)?)[eE][-+]?[0-9]+$`),
		regexp.MustCompile(`^[-+]?(?:\.[0-9]+|[0-9]+\.[0-9]*)$`),
	}
)

// Plain returns value as a YAML scalar: plain when YAML reads it back as the same string,
// quoted otherwise. It matches the JS yaml library for one-line values.
func Plain(value string) string {
	if controlChar.MatchString(value) {
		return doubleQuoted(value)
	}
	if notPlain.MatchString(value) {
		return quoted(value)
	}
	for _, tag := range coreTags {
		if tag.MatchString(value) {
			return quoted(value)
		}
	}
	return value
}

func quoted(value string) string {
	if strings.Contains(value, `"`) && !strings.Contains(value, "'") {
		return singleQuoted(value)
	}
	return doubleQuoted(value)
}

func singleQuoted(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

var escapes = map[rune]string{
	'"': `\"`, '\\': `\\`, '\b': `\b`, '\f': `\f`, '\n': `\n`, '\r': `\r`, '\t': `\t`,
	0: `\0`, 7: `\a`, 0x0b: `\v`, 0x1b: `\e`,
}

func doubleQuoted(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		if esc, ok := escapes[r]; ok {
			b.WriteString(esc)
			continue
		}
		if r < 0x20 {
			fmt.Fprintf(&b, `\x%02x`, r)
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}

// Emit returns the lines of key with value: a scalar on the key line, or a block list
// with one "  - item" line per item.
func Emit(key string, value any) []string {
	return emitStyled(key, value, "")
}

// emitStyled keeps the quote or block style of the value it replaces, as the JS yaml library does.
func emitStyled(key string, value any, old string) []string {
	items, isList := value.([]string)
	if isList {
		if len(items) == 0 {
			return []string{key + ": []"}
		}
		lines := []string{key + ":"}
		for _, item := range items {
			lines = append(lines, "  - "+Plain(item))
		}
		return lines
	}
	text := value.(string)
	if controlChar.MatchString(text) {
		old = `"`
	}
	switch {
	case strings.HasPrefix(old, `"`):
		return []string{key + ": " + doubleQuoted(text)}
	case strings.HasPrefix(old, "'"):
		return []string{key + ": " + singleQuoted(text)}
	case strings.HasPrefix(old, ">"), strings.HasPrefix(old, "|"):
		return []string{key + ": " + old[:1] + "-", "  " + text}
	}
	return []string{key + ": " + Plain(text)}
}

// Change sets fields in the frontmatter of document as a text edit. It replaces the value
// lines of a key that exists, and appends a missing key at the end of the frontmatter.
// Comments, other keys, key order, the body, and the line endings stay as they are.
func Change(document string, fields []Field) (string, error) {
	newline := "\n"
	if strings.Contains(document, "\r\n") {
		newline = "\r\n"
	}
	yamlText, rest, _, err := Split(strings.ReplaceAll(document, "\r\n", "\n"))
	if err != nil {
		return "", err
	}
	var lines []string
	if yamlText != "" {
		lines = strings.Split(yamlText, "\n")
	}
	for _, f := range fields {
		lines = setField(lines, f)
	}
	out := "---\n" + strings.Join(append(lines, ""), "\n") + rest
	return strings.ReplaceAll(out, "\n", newline), nil
}

func setField(lines []string, f Field) []string {
	start := keyLine(lines, f.Key)
	if start < 0 {
		return append(lines, Emit(f.Key, f.Value)...)
	}
	end := start + 1
	for end < len(lines) && isValueLine(lines[end]) {
		end++
	}
	old := strings.TrimSpace(lines[start][len(f.Key)+1:])
	out := append([]string{}, lines[:start]...)
	out = append(out, emitStyled(f.Key, f.Value, old)...)
	return append(out, lines[end:]...)
}

// keyLine returns the index of the top-level line of key, or -1.
func keyLine(lines []string, key string) int {
	for i, line := range lines {
		rest, ok := strings.CutPrefix(line, key+":")
		if ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			return i
		}
	}
	return -1
}

// isValueLine reports whether line continues the value of the key above it: an indented
// line, or a block list item at column 0.
func isValueLine(line string) bool {
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || line == "-" || strings.HasPrefix(line, "- ")
}

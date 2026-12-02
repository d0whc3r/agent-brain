// Package frontmatter reads the YAML fields of a Markdown note, and changes top-level fields
// as a text edit that keeps every other byte of the note.
package frontmatter

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v4"
)

// Split returns the YAML between the first two --- lines, the rest of the note from the
// closing --- line on, and the body after that line. text has LF line endings.
func Split(text string) (yamlText, rest, body string, err error) {
	lines := strings.Split(text, "\n")
	if strings.TrimSpace(lines[0]) != "---" {
		return "", "", "", errors.New("missing frontmatter")
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end == -1 {
		return "", "", "", errors.New("missing frontmatter end")
	}
	return strings.Join(lines[1:end], "\n"), strings.Join(lines[end:], "\n"), strings.Join(lines[end+1:], "\n"), nil
}

// Parse reads YAML text into its top-level keys. Text that is not a mapping gives no keys.
func Parse(text string) (map[string]*yaml.Node, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, err
	}
	fields := map[string]*yaml.Node{}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return fields, nil
	}
	root := resolve(doc.Content[0])
	if root.Kind != yaml.MappingNode {
		return fields, nil
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		key := root.Content[i]
		if _, dup := fields[key.Value]; dup {
			return nil, fmt.Errorf("Map keys must be unique at line %d, column %d", key.Line, key.Column)
		}
		fields[key.Value] = resolve(root.Content[i+1])
	}
	return fields, nil
}

func resolve(n *yaml.Node) *yaml.Node {
	for n.Kind == yaml.AliasNode && n.Alias != nil {
		n = n.Alias
	}
	return n
}

// Fields returns the YAML fields between the first two --- lines of a note.
// A note without frontmatter gives no fields. Invalid YAML returns an error.
func Fields(text string) (map[string]*yaml.Node, error) {
	yamlText, _, _, err := Split(strings.ReplaceAll(text, "\r\n", "\n"))
	if err != nil {
		return map[string]*yaml.Node{}, nil
	}
	return Parse(yamlText)
}

// ReadFields reads the frontmatter of the note at path. A note that cannot be read or has
// invalid YAML gives no fields and a warning on stderr, so one bad note does not hide every other note.
func ReadFields(path string, stderr io.Writer) map[string]*yaml.Node {
	data, err := os.ReadFile(path)
	if err == nil {
		var fields map[string]*yaml.Node
		if fields, err = Fields(string(data)); err == nil {
			return fields
		}
	}
	fmt.Fprintf(stderr, "skip %s: %s\n", path, FirstLine(err.Error()))
	return map[string]*yaml.Node{}
}

// FirstLine returns the first line of an error message.
func FirstLine(msg string) string {
	line, _, _ := strings.Cut(msg, "\n")
	return line
}

// Scalar returns a field as text, as the premise checks compare strings: a missing field
// or null is "", and a number or a boolean is its text.
func Scalar(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	n = resolve(n)
	switch {
	case n.Kind == yaml.SequenceNode:
		items := List(n)
		return strings.Join(items, ",")
	case n.Kind == yaml.MappingNode:
		return "[object Object]"
	case n.ShortTag() == "!!null":
		return ""
	case n.ShortTag() == "!!bool":
		return strings.ToLower(n.Value)
	}
	return n.Value
}

// List returns a field as a list of text. A missing field is empty, and a scalar is one item.
func List(n *yaml.Node) []string {
	if n == nil {
		return []string{}
	}
	n = resolve(n)
	if n.ShortTag() == "!!null" {
		return []string{}
	}
	if n.Kind != yaml.SequenceNode {
		return []string{Scalar(n)}
	}
	out := make([]string, len(n.Content))
	for i, item := range n.Content {
		out[i] = Scalar(item)
	}
	return out
}

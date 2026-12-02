package frontmatter

import (
	"slices"
	"testing"
)

// The expected notes come from the JS changeFields (lib/frontmatter.mjs) for the same input,
// except where a comment says the text edit keeps more of the note than the JS library.
func TestChangeMatchesJS(t *testing.T) {
	cases := []struct {
		name, document string
		fields         []Field
		want           string
	}{
		{"double quote kept", "---\nid: a\ntext: \"Quoted old\"\nstatus: active\n---\nbody\n",
			[]Field{{"id", "a"}, {"text", "Plain new"}}, "---\nid: a\ntext: \"Plain new\"\nstatus: active\n---\nbody\n"},
		{"single quote kept", "---\nid: a\ntext: 'Single old'\nstatus: active\n---\n",
			[]Field{{"id", "a"}, {"text", "it's new"}}, "---\nid: a\ntext: 'it''s new'\nstatus: active\n---\n"},
		{"plain becomes quoted", "---\nid: a\ntext: Plain old\nstatus: active\n---\n",
			[]Field{{"id", "a"}, {"text", "needs: quote"}}, "---\nid: a\ntext: \"needs: quote\"\nstatus: active\n---\n"},
		{"flow list and missing keys", "---\ntext: x\nrepos: [\"*\"]\nstatus: active\n---\n",
			[]Field{{"id", "a"}, {"repos", []string{"repo-a"}}, {"seen", []string{"2026-10-20 r correction"}}},
			"---\ntext: x\nrepos:\n  - repo-a\nstatus: active\nid: a\nseen:\n  - 2026-10-20 r correction\n---\n"},
		{"list at column 0", "---\ntext: x\nrepos:\n- a\n- b\nstatus: active\n---\n",
			[]Field{{"id", "a"}, {"repos", []string{"c"}}}, "---\ntext: x\nrepos:\n  - c\nstatus: active\nid: a\n---\n"},
		{"list grows", "---\nid: a\nseen:\n  - 2026-10-20 r correction\nstatus: candidate\n---\n",
			[]Field{{"id", "a"}, {"seen", []string{"2026-10-20 r correction", "2026-10-21 s defect"}}},
			"---\nid: a\nseen:\n  - 2026-10-20 r correction\n  - 2026-10-21 s defect\nstatus: candidate\n---\n"},
		{"folded block kept", "---\nid: a\ntext: >-\n  folded\n  text\nstatus: active\n---\n",
			[]Field{{"id", "a"}, {"text", "New"}}, "---\nid: a\ntext: >-\n  New\nstatus: active\n---\n"},
		{"double quote escapes", "---\nid: a\ntext: \"x\"\n---\n",
			[]Field{{"id", "a"}, {"text", `has "dq"`}}, "---\nid: a\ntext: \"has \\\"dq\\\"\"\n---\n"},
		{"crlf kept", "---\r\nid: a\r\nstatus: active\r\n---\r\nbody\r\n",
			[]Field{{"status", "dropped"}}, "---\r\nid: a\r\nstatus: dropped\r\n---\r\nbody\r\n"},
	}
	for _, c := range cases {
		got, err := Change(c.document, c.fields)
		if err != nil || got != c.want {
			t.Errorf("%s: Change = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if _, err := Change("no frontmatter\n", []Field{{"id", "a"}}); err == nil {
		t.Error("Change without frontmatter succeeded")
	}
}

func TestScalarAndList(t *testing.T) {
	fields, err := Parse("a: 2026-10-24\nb: 42\nc: True\nd:\ne: ~\nf: \"null\"\ng: [x, 1]\nh: one\n")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"a": "2026-10-24", "b": "42", "c": "true", "d": "", "e": "", "f": "null", "g": "x,1", "missing": ""} {
		if got := Scalar(fields[key]); got != want {
			t.Errorf("Scalar(%s) = %q, want %q", key, got, want)
		}
	}
	if got := List(fields["g"]); !slices.Equal(got, []string{"x", "1"}) {
		t.Errorf("List(g) = %v", got)
	}
	if got := List(fields["h"]); !slices.Equal(got, []string{"one"}) {
		t.Errorf("List(h) = %v", got)
	}
	if got := List(fields["d"]); len(got) != 0 {
		t.Errorf("List(d) = %v", got)
	}
}

func TestFieldsWithoutFrontmatter(t *testing.T) {
	fields, err := Fields("# Title\n")
	if err != nil || len(fields) != 0 {
		t.Fatalf("Fields = %v, %v", fields, err)
	}
	if _, err := Fields("---\na: b: c\n---\n"); err == nil {
		t.Fatal("invalid YAML parsed")
	}
	if _, err := Parse("a: 1\na: 2\n"); err == nil {
		t.Fatal("duplicate key parsed")
	}
}

package cli

import (
	"errors"
	"slices"
	"testing"
)

func TestBooleanFlagRejectsValue(t *testing.T) {
	spec := map[string]Kind{"apply": Bool}
	if _, err := Parse([]string{"--apply=false"}, spec); !isUsage(err, "flag --apply takes no value") {
		t.Fatalf("err = %v", err)
	}
	if f, _ := Parse([]string{"--apply"}, spec); !f.Bool("apply") {
		t.Fatal("--apply not set")
	}
	if f, _ := Parse(nil, spec); f.Bool("apply") {
		t.Fatal("apply set without flag")
	}
}

func isUsage(err error, msg string) bool {
	var u *UsageError
	return errors.As(err, &u) && u.Msg == msg
}

func TestParse(t *testing.T) {
	spec := map[string]Kind{"repo": List, "scope": String, "json": Bool}
	f, err := Parse([]string{"a", "--repo", "x", "--scope=", "b", "--repo=-y", "--json", "--", "--c"}, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.Pos, []string{"a", "b", "--c"}) || !slices.Equal(f.List("repo"), []string{"x", "-y"}) || !f.Bool("json") {
		t.Fatalf("flags = %+v", f)
	}
	if v, ok := f.Value("scope"); !ok || v != "" {
		t.Fatalf("scope = %q, %v", v, ok)
	}
	if _, ok := f.Value("missing"); ok {
		t.Fatal("unset flag present")
	}
	if f, _ := Parse([]string{"--scope", "--json"}, spec); f.Str("scope") != "--json" {
		t.Fatalf("a string flag takes the next argument: %+v", f)
	}
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--bogus"}, "unknown flag --bogus"},
		{[]string{"-x"}, "unknown flag -x"},
		{[]string{"--scope"}, "flag --scope needs a value"},
		{[]string{"-h"}, ""},
		{[]string{"x", "--help"}, ""},
		{[]string{"--help", "--bogus"}, "unknown flag --bogus"},
		{[]string{"--help=1"}, "flag --help takes no value"},
	} {
		if _, err := Parse(c.args, spec); !isUsage(err, c.msg) {
			t.Errorf("Parse(%q) = %v, want usage %q", c.args, err, c.msg)
		}
	}
}

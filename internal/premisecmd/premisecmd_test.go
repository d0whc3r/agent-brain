package premisecmd

import (
	"errors"
	"io"
	"regexp"
	"testing"

	"github.com/d0whc3r/agent-brain/internal/cli"
)

func TestCliHelpAndScope(t *testing.T) {
	t.Setenv("BRAIN_HOME", t.TempDir())
	for _, args := range [][]string{{"show", "--help"}, {"rm", "-h"}, {"promote", "--help"}, {"check", "-h"}} {
		_, err := Run(args, io.Discard, io.Discard)
		var usage *cli.UsageError
		if !errors.As(err, &usage) || usage.Msg != "" {
			t.Errorf("%v: err = %v", args, err)
		}
	}
	for _, c := range []struct {
		args    []string
		pattern string
	}{
		{[]string{"list", "--scope", "nope"}, `unknown scope "nope"`},
		{[]string{"search", "x", "--scope", "nope"}, `unknown scope "nope"`},
		{[]string{"list", "--status", ""}, "needs --status active or candidate"},
		{[]string{"search", "x", "--status", ""}, "needs --status active or candidate"},
	} {
		_, err := Run(c.args, io.Discard, io.Discard)
		if err == nil || !regexp.MustCompile(c.pattern).MatchString(err.Error()) {
			t.Errorf("%v: err = %v", c.args, err)
		}
	}
}

// Package cli holds the flag parser, the usage error, and the exit codes that every command shares.
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
)

// Kind is the type of a flag in a spec.
type Kind int

const (
	String Kind = iota
	List
	Bool
)

// UsageError is a bad command line. The command prints its message, or the usage when the
// message is empty, and exits 1.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

// Usage returns a UsageError with msg.
func Usage(msg string) error { return &UsageError{Msg: msg} }

// ErrBadName marks a bad skill name, which exits 1 like a missing file.
var ErrBadName = errors.New("bad name")

type badName struct{ msg string }

func (e badName) Error() string        { return e.msg }
func (e badName) Is(target error) bool { return target == ErrBadName }

// BadName returns an error with msg that exits 1.
func BadName(msg string) error { return badName{msg: msg} }

// ExitCode returns 1 for a missing premise, skill, or file, or a bad skill name, and 2 for any other error.
func ExitCode(err error) int {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrBadName) {
		return 1
	}
	return 2
}

// Flags is a parsed command line: the positionals and each flag value in order.
type Flags struct {
	Pos  []string
	vals map[string][]string
}

// Value returns the last value of a string flag, and whether the flag was given.
func (f Flags) Value(name string) (string, bool) {
	v, ok := f.vals[name]
	if !ok {
		return "", false
	}
	return v[len(v)-1], true
}

// Str returns the last value of a string flag, or "" when the flag was not given.
func (f Flags) Str(name string) string {
	v, _ := f.Value(name)
	return v
}

// List returns every value of a list flag, or an empty list.
func (f Flags) List(name string) []string {
	return append([]string{}, f.vals[name]...)
}

// Bool reports whether a boolean flag was given.
func (f Flags) Bool(name string) bool {
	_, ok := f.vals[name]
	return ok
}

// Parse reads args with the flags of spec. A flag value comes from --name=value or from the
// next argument, and may be empty. Positionals can come anywhere, and every argument after
// "--" is a positional. -h and --help return an empty UsageError, as do an unknown flag, a
// string or list flag at the end with no value, and --name=value for a boolean flag.
func Parse(args []string, spec map[string]Kind) (Flags, error) {
	f := Flags{vals: map[string][]string{}}
	help := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			f.Pos = append(f.Pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			name, value, hasValue := strings.Cut(arg[2:], "=")
			raw := "--" + name
			if name == "help" {
				if hasValue {
					return f, Usage("flag " + raw + " takes no value")
				}
				help = true
				continue
			}
			kind, known := spec[name]
			if !known {
				return f, Usage("unknown flag " + raw)
			}
			if kind != Bool && !hasValue && i+1 < len(args) {
				i++
				value, hasValue = args[i], true
			}
			if kind != Bool && !hasValue {
				return f, Usage("flag " + raw + " needs a value")
			}
			if kind == Bool && hasValue {
				return f, Usage("flag " + raw + " takes no value")
			}
			f.vals[name] = append(f.vals[name], value)
			continue
		}
		if len(arg) > 1 && arg[0] == '-' {
			for _, c := range arg[1:] {
				if c != 'h' {
					return f, Usage("unknown flag -" + string(c))
				}
				help = true
			}
			continue
		}
		f.Pos = append(f.Pos, arg)
	}
	if help {
		return f, Usage("")
	}
	return f, nil
}

// Quote returns s as JSON.stringify writes it, for a value inside an error message.
func Quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

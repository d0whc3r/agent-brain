package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/d0whc3r/agent-brain/internal/cli"
)

// object is a JSON object that keeps the key order of the file, so an edit of a user config
// moves no key.
type object []member

type member struct {
	key string
	val any
}

func (o object) get(key string) any {
	for _, m := range o {
		if m.key == key {
			return m.val
		}
	}
	return nil
}

// with returns a copy of o with key set to val: in place when key exists, else at the end.
func (o object) with(key string, val any) object {
	out := make(object, 0, len(o)+1)
	found := false
	for _, m := range o {
		if m.key == key {
			m.val = val
			found = true
		}
		out = append(out, m)
	}
	if !found {
		out = append(out, member{key, val})
	}
	return out
}

func (o object) without(key string) object {
	out := make(object, 0, len(o))
	for _, m := range o {
		if m.key != key {
			out = append(out, m)
		}
	}
	return out
}

// parseJSON reads text into object, []any, string, json.Number, bool, and nil values. The
// error names the file, so the user knows which file to fix.
func parseJSON(path, text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err == nil {
		if _, extra := dec.Token(); extra != io.EOF {
			err = errors.New("unexpected data after the JSON value")
		}
	}
	if err != nil {
		return nil, errors.New(path + " is not valid JSON: " + err.Error())
	}
	return v, nil
}

// parseObject reads a file whose top level must be a JSON object.
func parseObject(path, text string) (object, error) {
	v, err := parseJSON(path, text)
	if err != nil {
		return nil, err
	}
	o, ok := v.(object)
	if !ok {
		return nil, errors.New(path + " is not valid JSON: the top level is not an object")
	}
	return o, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	if delim == '[' {
		list := []any{}
		for dec.More() {
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		_, err = dec.Token()
		return list, err
	}
	o := object{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		v, err := decodeValue(dec)
		if err != nil {
			return nil, err
		}
		o = append(o, member{key.(string), v})
	}
	_, err = dec.Token()
	return o, err
}

// formatJSON writes v as JSON.stringify(v, null, 2) does, with a final newline.
func formatJSON(v any) string {
	var compact, out bytes.Buffer
	writeCompact(&compact, v)
	if err := json.Indent(&out, compact.Bytes(), "", "  "); err != nil {
		panic("formatJSON: " + err.Error())
	}
	return out.String() + "\n"
}

// compactJSON writes v as JSON.stringify(v) does.
func compactJSON(v any) string {
	var b bytes.Buffer
	writeCompact(&b, v)
	return b.String()
}

func writeCompact(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case object:
		b.WriteByte('{')
		for i, m := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(cli.Quote(m.key))
			b.WriteByte(':')
			writeCompact(b, m.val)
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeCompact(b, item)
		}
		b.WriteByte(']')
	default:
		enc := json.NewEncoder(b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(x); err != nil {
			panic("writeCompact: " + err.Error())
		}
		b.Truncate(b.Len() - 1)
	}
}

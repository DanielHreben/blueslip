// Package jsonedit edits other tools' JSON settings files safely (decision
// 0037): it keeps the keys in their order and the file's indentation, checks
// the result before swapping it in, and refuses rather than risk the file.
package jsonedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Value is a JSON value whose objects keep their keys in order. Exactly one
// of its fields is used, by Kind.
type Value struct {
	Kind    Kind
	Members []Member // KindObject
	Items   []*Value // KindArray
	Literal string   // KindLiteral: a string, number, true, false or null, as JSON text
}

// Member is one key of an object.
type Member struct {
	Key   string
	Value *Value
}

// Kind says which field of a Value is used.
type Kind int

// The kinds of value.
const (
	KindLiteral Kind = iota
	KindObject
	KindArray
)

// RefusedError is an edit Blue Slip didn't make, and why.
type RefusedError struct {
	Path   string
	Reason string
}

func (r *RefusedError) Error() string { return "left " + r.Path + " as it was: " + r.Reason }

// Change edits the tree; it reports whether it changed anything.
type Change func(root *Value) (bool, error)

// Strip removes from a tree what a change may add or remove, so that two
// trees that differ only there compare equal.
type Strip func(root *Value)

const (
	newFileMode   fs.FileMode = 0o600
	defaultIndent             = "  "
)

// Edit applies change to the JSON file at path. A missing file starts as an
// empty object. strip says what the change may touch: the written file must
// differ from the original only there. A link is followed and the file it
// leads to is edited. It returns whether the file was written; a refusal is a
// *Refused.
func Edit(path string, change Change, strip Strip) (bool, error) {
	target, err := resolve(path)
	if err != nil {
		return false, err
	}
	orig, mode, err := read(target)
	if err != nil {
		return false, err
	}
	before, err := parseOrEmpty(target, orig)
	if err != nil {
		return false, err
	}
	after := before.Clone()
	changed, err := change(after)
	if err != nil || !changed {
		return false, err
	}
	out := Encode(after, indentOf(orig))
	return true, swapIn(target, orig, mode, out, func(written *Value) bool {
		a, b := before.Clone(), written.Clone()
		strip(a)
		strip(b)
		return a.Equal(b)
	})
}

// resolve follows links to the file they lead to; a missing file is fine.
func resolve(path string) (string, error) {
	target, err := filepath.EvalSymlinks(path)
	switch {
	case err == nil:
		return target, nil
	case errors.Is(err, fs.ErrNotExist):
		if dest, linkErr := os.Readlink(path); linkErr == nil { // a link to a file not made yet
			if !filepath.IsAbs(dest) {
				dest = filepath.Join(filepath.Dir(path), dest)
			}
			return dest, nil
		}
		return path, nil
	}
	return "", &RefusedError{Path: path, Reason: "can't follow it: " + err.Error()}
}

// read returns the file's bytes and mode; a missing file is nil and the mode for a new one.
func read(path string) ([]byte, fs.FileMode, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the settings file being edited
	if errors.Is(err, fs.ErrNotExist) {
		return nil, newFileMode, nil
	}
	if err != nil {
		return nil, 0, &RefusedError{Path: path, Reason: "can't read it: " + err.Error()}
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, 0, &RefusedError{Path: path, Reason: "can't read it: " + err.Error()}
	}
	return b, fi.Mode().Perm(), nil
}

func parseOrEmpty(path string, b []byte) (*Value, error) {
	if b == nil {
		return &Value{Kind: KindObject}, nil
	}
	v, err := Parse(b)
	if err != nil {
		return nil, &RefusedError{Path: path, Reason: "it isn't JSON Blue Slip can read: " + err.Error()}
	}
	if v.Kind != KindObject {
		return nil, &RefusedError{Path: path, Reason: "it isn't a JSON object"}
	}
	return v, nil
}

// swapIn writes out next to path with its mode, checks it, and renames it over path.
func swapIn(path string, orig []byte, mode fs.FileMode, out []byte, onlyExpected func(*Value) bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".blueslip-*")
	if err != nil {
		return &RefusedError{Path: path, Reason: "can't write next to it: " + err.Error()}
	}
	done := false
	defer func() {
		if !done {
			_ = os.Remove(tmp.Name()) //nolint:errcheck // best-effort cleanup of our own temp file
		}
	}()
	if werr := writeTemp(tmp, mode, out); werr != nil {
		return &RefusedError{Path: path, Reason: "can't write next to it: " + werr.Error()}
	}
	if cerr := check(tmp.Name(), onlyExpected); cerr != nil {
		return &RefusedError{Path: path, Reason: cerr.Error()}
	}
	now, _, err := read(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, orig) {
		return &RefusedError{Path: path, Reason: "it changed while Blue Slip was editing it"}
	}
	if rerr := os.Rename(tmp.Name(), path); rerr != nil {
		return &RefusedError{Path: path, Reason: "can't replace it: " + rerr.Error()}
	}
	done = true
	return nil
}

func writeTemp(f *os.File, mode fs.FileMode, out []byte) error {
	_, werr := f.Write(out)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		return err
	}
	return os.Chmod(f.Name(), mode) //nolint:wrapcheck // as above
}

// check reads the written file back and checks it differs only where expected.
func check(path string, onlyExpected func(*Value) bool) error {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the temp file just written
	if err != nil {
		return fmt.Errorf("can't read back the new file: %w", err)
	}
	v, err := Parse(b)
	if err != nil {
		return fmt.Errorf("the new file isn't JSON: %w", err)
	}
	if !onlyExpected(v) {
		return errors.New("the new file differs in more than the hook")
	}
	return nil
}

// indentOf is the file's indentation unit: the leading space of its first
// indented line, else two spaces.
func indentOf(b []byte) string {
	for line := range strings.SplitSeq(string(b), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed != "" && len(trimmed) < len(line) {
			return line[:len(line)-len(trimmed)]
		}
	}
	return defaultIndent
}

// Parse reads one JSON value, keeping object keys in order.
func Parse(b []byte) (*Value, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := parseValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one JSON value")
	}
	return v, nil
}

func parseValue(d *json.Decoder) (*Value, error) {
	tok, err := d.Token()
	if err != nil {
		return nil, err //nolint:wrapcheck // the decoder's error says where the JSON breaks
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '{' {
			return parseObject(d)
		}
		return parseArray(d) // Token returns only '{' or '[' here: closing delimiters end parseObject and parseArray
	case json.Number:
		return &Value{Kind: KindLiteral, Literal: t.String()}, nil
	case string:
		return Str(t), nil
	case bool:
		return &Value{Kind: KindLiteral, Literal: strconv.FormatBool(t)}, nil
	default: // nil: the decoder's only other token
		return &Value{Kind: KindLiteral, Literal: "null"}, nil
	}
}

func parseObject(d *json.Decoder) (*Value, error) {
	v := &Value{Kind: KindObject}
	for d.More() {
		tok, err := d.Token()
		if err != nil {
			return nil, err //nolint:wrapcheck // as in parseValue
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("an object key that isn't a string") // the decoder doesn't allow one
		}
		val, err := parseValue(d)
		if err != nil {
			return nil, err
		}
		v.Members = append(v.Members, Member{Key: key, Value: val})
	}
	_, err := d.Token() // the closing brace
	return v, err       //nolint:wrapcheck // as in parseValue
}

func parseArray(d *json.Decoder) (*Value, error) {
	v := &Value{Kind: KindArray}
	for d.More() {
		item, err := parseValue(d)
		if err != nil {
			return nil, err
		}
		v.Items = append(v.Items, item)
	}
	_, err := d.Token() // the closing bracket
	return v, err       //nolint:wrapcheck // as in parseValue
}

// Encode writes v as indented JSON, ending in a newline.
func Encode(v *Value, indent string) []byte {
	var b bytes.Buffer
	writeValue(&b, v, indent, "")
	b.WriteByte('\n')
	return b.Bytes()
}

func writeValue(b *bytes.Buffer, v *Value, indent, prefix string) {
	switch {
	case v.Kind == KindObject && len(v.Members) == 0:
		b.WriteString("{}")
	case v.Kind == KindObject:
		b.WriteString("{\n")
		for i, m := range v.Members {
			b.WriteString(prefix + indent + Str(m.Key).Literal + ": ")
			writeValue(b, m.Value, indent, prefix+indent)
			b.WriteString(separator(i, len(v.Members)))
		}
		b.WriteString(prefix + "}")
	case v.Kind == KindArray && len(v.Items) == 0:
		b.WriteString("[]")
	case v.Kind == KindArray:
		b.WriteString("[\n")
		for i, item := range v.Items {
			b.WriteString(prefix + indent)
			writeValue(b, item, indent, prefix+indent)
			b.WriteString(separator(i, len(v.Items)))
		}
		b.WriteString(prefix + "]")
	default:
		b.WriteString(v.Literal)
	}
}

func separator(i, n int) string {
	if i < n-1 {
		return ",\n"
	}
	return "\n"
}

// Clone copies v deeply.
func (v *Value) Clone() *Value {
	c := &Value{Kind: v.Kind, Literal: v.Literal}
	for _, m := range v.Members {
		c.Members = append(c.Members, Member{Key: m.Key, Value: m.Value.Clone()})
	}
	for _, item := range v.Items {
		c.Items = append(c.Items, item.Clone())
	}
	return c
}

// Equal reports whether v and w are the same JSON, keys in the same order.
func (v *Value) Equal(w *Value) bool {
	if v.Kind != w.Kind || v.Literal != w.Literal || len(v.Members) != len(w.Members) || len(v.Items) != len(w.Items) {
		return false
	}
	for i, m := range v.Members {
		if m.Key != w.Members[i].Key || !m.Value.Equal(w.Members[i].Value) {
			return false
		}
	}
	for i, item := range v.Items {
		if !item.Equal(w.Items[i]) {
			return false
		}
	}
	return true
}

// Get is the value at key in an object, or nil.
func (v *Value) Get(key string) *Value {
	if v == nil || v.Kind != KindObject {
		return nil
	}
	for _, m := range v.Members {
		if m.Key == key {
			return m.Value
		}
	}
	return nil
}

// Elems is an array's items, or none for any other value or nil.
func (v *Value) Elems() []*Value {
	if v == nil || v.Kind != KindArray {
		return nil
	}
	return v.Items
}

// Set puts val at key in an object, in place if the key is there, else last.
func (v *Value) Set(key string, val *Value) {
	for i, m := range v.Members {
		if m.Key == key {
			v.Members[i].Value = val
			return
		}
	}
	v.Members = append(v.Members, Member{Key: key, Value: val})
}

// Delete removes key from an object.
func (v *Value) Delete(key string) {
	for i, m := range v.Members {
		if m.Key == key {
			v.Members = append(v.Members[:i], v.Members[i+1:]...)
			return
		}
	}
}

// String is the Go string a string literal holds, or "" for any other value.
func (v *Value) String() string {
	if v == nil || v.Kind != KindLiteral {
		return ""
	}
	var s string
	if err := json.Unmarshal([]byte(v.Literal), &s); err != nil {
		return ""
	}
	return s
}

// Str is a string literal, leaving <, > and & as they are.
func Str(s string) *Value {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s) //nolint:errcheck,errchkjson,gosec,revive // a string always encodes
	return &Value{Kind: KindLiteral, Literal: strings.TrimSuffix(buf.String(), "\n")}
}

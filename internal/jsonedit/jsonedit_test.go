package jsonedit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const settings = `{
    "model": "opus",
    "env": {"B": "2", "A": "1"},
    "list": [1, 2.50, true, null, "x<y>"],
    "empty": {},
    "none": []
}
`

// addHook sets "hook": "on"; stripHook removes it.
func addHook(root *Value) (bool, error) {
	if root.Get("hook") != nil {
		return false, nil
	}
	root.Set("hook", Str("on"))
	return true, nil
}

func stripHook(root *Value) { root.Delete("hook") }

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func readString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // G304: a file the test made
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEditKeepsOrderAndIndent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, settings, 0o640)
	written, err := Edit(path, addHook, stripHook)
	if err != nil || !written {
		t.Fatalf("written %v, %v", written, err)
	}
	want := `{
    "model": "opus",
    "env": {
        "B": "2",
        "A": "1"
    },
    "list": [
        1,
        2.50,
        true,
        null,
        "x<y>"
    ],
    "empty": {},
    "none": [],
    "hook": "on"
}
`
	if got := readString(t, path); got != want {
		t.Fatalf("got\n%s", got)
	}
	if fi, statErr := os.Stat(path); statErr != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, %v", fi.Mode(), statErr)
	}
	if again, editErr := Edit(path, addHook, stripHook); editErr != nil || again {
		t.Errorf("second edit: written %v, %v", again, editErr)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Errorf("left files behind: %v %v", entries, err)
	}
}

func TestEditMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.json")
	if _, err := Edit(path, addHook, stripHook); err != nil {
		t.Fatal(err)
	}
	if got := readString(t, path); got != "{\n  \"hook\": \"on\"\n}\n" {
		t.Fatalf("got %q", got)
	}
}

func TestEditFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink("dotfiles/settings.json", link); err != nil {
		t.Fatal(err)
	}
	if _, err := Edit(link, addHook, stripHook); err != nil { // a link to a file not made yet
		t.Fatal(err)
	}
	write(t, target, `{"a": 1}`, 0o600)
	if _, err := Edit(link, addHook, stripHook); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}
	if got := readString(t, target); !strings.Contains(got, `"hook": "on"`) || !strings.Contains(got, `"a": 1`) {
		t.Fatalf("target %q", got)
	}
}

func TestEditRefuses(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]struct {
		body   string
		change Change
		want   string
	}{
		"not JSON":      {body: "{ // comment\n}", change: addHook, want: "isn't JSON"},
		"two values":    {body: "{} {}", change: addHook, want: "more than one"},
		"not an object": {body: "[1]", change: addHook, want: "isn't a JSON object"},
		"touches more": {body: `{"a": 1}`, change: func(root *Value) (bool, error) {
			root.Set("a", Str("2"))
			return true, nil
		}, want: "differs in more than the hook"},
		"changed meanwhile": {body: `{"a": 1}`, change: func(root *Value) (bool, error) {
			write(t, filepath.Join(dir, "changed meanwhile.json"), `{"a": 2}`, 0o600)
			return addHook(root)
		}, want: "changed while"},
	}
	for name, c := range cases {
		path := filepath.Join(dir, name+".json")
		write(t, path, c.body, 0o600)
		before := readString(t, path)
		_, err := Edit(path, c.change, stripHook)
		var r *RefusedError
		if !errors.As(err, &r) || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), path) {
			t.Errorf("%s: %v", name, err)
		}
		if name != "changed meanwhile" && readString(t, path) != before {
			t.Errorf("%s: file changed", name)
		}
	}
}

func TestEditChangeError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	boom := errors.New("boom")
	if _, err := Edit(path, func(*Value) (bool, error) { return false, boom }, stripHook); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
}

func TestEditUnreadable(t *testing.T) {
	dir := t.TempDir()
	loop := filepath.Join(dir, "loop.json")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if _, err := Edit(loop, addHook, stripHook); err == nil || !strings.Contains(err.Error(), "can't follow") {
		t.Errorf("loop: %v", err)
	}
	folder := filepath.Join(dir, "folder.json")
	if err := os.Mkdir(folder, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Edit(folder, addHook, stripHook); err == nil || !strings.Contains(err.Error(), "can't read") {
		t.Errorf("folder: %v", err)
	}
	noDir := filepath.Join(dir, "missing", "s.json")
	if _, err := Edit(noDir, addHook, stripHook); err == nil || !strings.Contains(err.Error(), "can't write next") {
		t.Errorf("missing folder: %v", err)
	}
}

func TestParseErrors(t *testing.T) {
	for _, body := range []string{"", "{", `{"a" 1}`, `{"a": [1,}`, `[1 2]`, `{"a": {"b": x}}`} {
		if _, err := Parse([]byte(body)); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
}

func TestValueHelpers(t *testing.T) {
	v, err := Parse([]byte(`{"s": "hi", "n": 1, "o": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	if v.Get("s").String() != "hi" || v.Get("n").String() != "" || v.Get("missing") != nil ||
		v.Get("s").Get("x") != nil || v.Get("missing").Get("x") != nil || (*Value)(nil).String() != "" {
		t.Error("Get or String")
	}
	v.Set("n", Str("2"))
	v.Delete("o")
	v.Delete("missing")
	if out := Encode(v, "\t"); string(out) != "{\n\t\"s\": \"hi\",\n\t\"n\": \"2\"\n}\n" {
		t.Errorf("got %q", out)
	}
	if (&Value{Kind: KindLiteral, Literal: "1"}).String() != "" {
		t.Error("number as string")
	}
}

func TestEqualAndClone(t *testing.T) {
	a, _ := Parse([]byte(`{"a": [1, {"b": 2}]}`)) //nolint:errcheck // valid JSON
	for _, other := range []string{`{"a": [1, {"b": 3}]}`, `{"a": [1, {"c": 2}]}`, `{"a": [2, {"b": 2}]}`, `{"b": 1}`} {
		b, _ := Parse([]byte(other)) //nolint:errcheck // valid JSON
		if a.Equal(b) {
			t.Errorf("%s equals", other)
		}
	}
	if !a.Equal(a.Clone()) {
		t.Error("clone differs")
	}
}

func TestIndentOf(t *testing.T) {
	for body, want := range map[string]string{"{}": "  ", "{\n\t\"a\": 1\n}": "\t", "{\n\n   \"a\": 1}": "   "} {
		if got := indentOf([]byte(body)); got != want {
			t.Errorf("%q: %q", body, got)
		}
	}
}

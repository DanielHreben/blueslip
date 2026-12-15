package notify

import (
	"errors"
	"strings"
	"testing"
)

func TestAppPostLaunchesTheBundle(t *testing.T) {
	var got []string
	a := &App{
		Path: "/Users/x/Applications/BlueSlip.app", Log: "/Users/x/Library/Logs/blueslip/requests.jsonl",
		start: func(name string, args ...string) error { got = append([]string{name}, args...); return nil },
	}
	err := a.Post(Notification{Title: "work-key → server", Subtitle: "claude · infra", Body: "why\nssh server"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"open", "-g", "-n", "/Users/x/Applications/BlueSlip.app", "--args", "post",
		"work-key → server", "claude · infra", "why\nssh server", "/Users/x/Library/Logs/blueslip/requests.jsonl",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q", got)
	}
}

func TestAppTestReportsPermission(t *testing.T) {
	for out, wantErr := range map[string]string{
		"authorized\n":     "",
		"denied\n":         "are off",
		"not-determined\n": "not allowed yet",
		"":                 "no answer",
	} {
		a := &App{Path: "/A/BlueSlip.app", check: func() (string, error) { return out, nil }}
		err := a.Test()
		if (wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), wantErr)) {
			t.Errorf("%q: err %v", out, err)
		}
	}
	a := &App{Path: "/A/BlueSlip.app", check: func() (string, error) { return "", errors.New("boom") }}
	if a.Test() == nil {
		t.Errorf("check error swallowed")
	}
}

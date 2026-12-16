package wrap

import (
	"strings"
	"testing"

	"github.com/DanielHreben/blueslip/internal/backend"
	"github.com/DanielHreben/blueslip/internal/config"
)

const (
	bitwardenName = "bitwarden"
	sockA         = "/run/a.sock"
	sockB         = "/run/b.sock"
)

type namedBackend struct {
	fakeBackend

	name string
}

func (b namedBackend) Name() string { return b.name }

func TestOpenBackends(t *testing.T) {
	got, err := openBackends([]config.KeyAgent{
		{Backend: bitwardenName, Socket: sockA},
		{Backend: "nope"},
		{Backend: bitwardenName, Socket: sockB},
	})
	if err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("error %v", err)
	}
	if len(got) != 2 || got[0].Socket() != sockA || got[1].Socket() != sockB {
		t.Errorf("opened %v", got)
	}
	t.Setenv("HOME", "")
	if _, err := openBackends([]config.KeyAgent{{Backend: bitwardenName}}); err == nil {
		t.Error("no error without a home folder")
	}
}

func TestNoListGuardsEveryKindAtItsDefault(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	got, err := openBackends(nil)
	want := backend.OpenDefaults("/home/me")
	if err != nil || len(got) != len(want) {
		t.Fatalf("got %v, %v; want %v", got, err, want)
	}
	for i := range want {
		if got[i].Name() != want[i].Name() || got[i].Socket() != want[i].Socket() {
			t.Errorf("agent %d: %s at %s", i, got[i].Name(), got[i].Socket())
		}
	}
}

func TestListedAgentsOnly(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	got, err := openBackends([]config.KeyAgent{{Backend: "secretive", Socket: sockA}})
	if err != nil || len(got) != 1 || got[0].Name() != "secretive" {
		t.Fatalf("got %v, %v", got, err)
	}
	env := Env{Backends: got}
	for _, b := range backend.OpenDefaults("/home/me") {
		if b.Name() == bitwardenName && env.guardedAgent(b.Socket()) != nil {
			t.Error("bitwarden's default socket is guarded though the list names only secretive")
		}
	}
}

func TestGuardedAgentAndLabel(t *testing.T) {
	first := namedBackend{fakeBackend{socket: sockA}, bitwardenName}
	second := namedBackend{fakeBackend{socket: sockB}, "secondkind"}
	env := Env{Backends: []backend.Backend{first, second}}
	if got := env.guardedAgent(sockB); got != second {
		t.Fatalf("guarded agent %v", got)
	}
	if env.guardedAgent("/run/c.sock") != nil {
		t.Fatal("an unknown socket is guarded")
	}
	r := &request{env: env, agent: second}
	if got := r.agentLabel(); got != "secondkind" {
		t.Errorf("label %q", got)
	}
	r.env.Backends = []backend.Backend{first, namedBackend{fakeBackend{socket: sockB}, bitwardenName}}
	r.agent = first
	if got := r.agentLabel(); got != "bitwarden ("+sockA+")" {
		t.Errorf("same-kind label %q", got)
	}
	r.env.Backends = []backend.Backend{first}
	if got := r.agentLabel(); got != "" {
		t.Errorf("one agent: label %q", got)
	}
	r.agent = nil
	if got := r.agentLabel(); got != "" {
		t.Errorf("no agent: label %q", got)
	}
}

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

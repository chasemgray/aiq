package codex

import (
	"slices"
	"testing"
)

// Codex prefers these to the account's auth.json, so a launch drops them
// unless the caller asks to inherit them.
func TestEnvDropsLoginsFromTheEnvironment(t *testing.T) {
	names := []string{"OPENAI_API_KEY", "CODEX_API_KEY", "CODEX_ACCESS_TOKEN"}
	for _, name := range names {
		t.Setenv(name, "invented")
	}
	p := &Provider{}
	for _, inherit := range []bool{false, true} {
		env := p.Env(t.TempDir(), false, inherit)
		for _, name := range names {
			if got := slices.Contains(env, name+"=invented"); got != inherit {
				t.Errorf("inherit=%v: %s present = %v", inherit, name, got)
			}
		}
	}
}

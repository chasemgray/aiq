package claude

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/orlenko/aiq/internal/overlay"
)

const inventedToken = "invented-token-for-tests-0001"

func tokensIn(env []string) (out []string) {
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, tokenEnvVar+"="); ok {
			out = append(out, v)
		}
	}
	return out
}

func TestCheckToken(t *testing.T) {
	if got, err := CheckToken("  " + inventedToken + "\r\n"); err != nil || got != inventedToken {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, bad := range []string{"", "\n", "short", "sk-ant-api-invented-0001-0002", inventedToken + "\n" + inventedToken, inventedToken + " x", inventedToken + "\x00"} {
		_, err := CheckToken(bad)
		if err == nil {
			t.Errorf("%q accepted", bad)
		} else if v := strings.TrimSpace(bad); v != "" && strings.Contains(err.Error(), v) {
			t.Errorf("the error repeats its input: %v", err)
		}
	}
}

func TestTokenFileIsPrivate(t *testing.T) {
	home := filepath.Join(t.TempDir(), "acct")
	if err := SaveToken(home, inventedToken, time.Now()); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(tokenPath(home))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if !HasCredential(home, false) {
		t.Error("a token home has no credential")
	}
	// The overlay sync must never link it into, or out of, the real home.
	if !slices.ContainsFunc(OverlaySpec(home).SkipPrefixes, func(p string) bool { return strings.HasPrefix(tokenFile, p) }) {
		t.Errorf("the overlay sync does not skip %s", tokenFile)
	}
	if err := DeleteToken(home); err != nil || HasToken(home) {
		t.Errorf("after DeleteToken: err %v, has %v", err, HasToken(home))
	}
	if err := DeleteToken(home); err != nil {
		t.Errorf("deleting no token: %v", err)
	}
}

// A token goes to launches on its own account and no other.
func TestEnvGivesTheTokenToItsAccountOnly(t *testing.T) {
	withToken, without := t.TempDir(), t.TempDir()
	if err := SaveToken(withToken, inventedToken, time.Now()); err != nil {
		t.Fatal(err)
	}
	const callers = "callers-own-invented-token"
	p := &Provider{}
	for _, c := range []struct {
		name    string
		home    string
		native  bool
		inherit bool
		parent  string // CLAUDE_CONFIG_DIR
		ambient string
		want    []string
	}{
		{"token account", withToken, false, false, "", "", []string{inventedToken}},
		{"token account, ambient token", withToken, false, false, "", callers, []string{inventedToken}},
		{"token account, inherited token", withToken, false, true, "", callers, []string{callers}},
		{"token account, nothing to inherit", withToken, false, true, "", "", []string{inventedToken}},
		{"other account", without, false, false, "", callers, nil},
		{"other account, from a token session", without, false, false, withToken, inventedToken, nil},
		{"other account, inheriting from a token session", without, false, true, withToken, inventedToken, nil},
		{"native account, inheriting from a token session", without, true, true, withToken, inventedToken, nil},
		{"native account", withToken, true, false, "", "", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", c.parent)
			t.Setenv(tokenEnvVar, c.ambient)
			if c.ambient == "" {
				os.Unsetenv(tokenEnvVar)
			}
			if got := tokensIn(p.Env(c.home, c.native, c.inherit)); !slices.Equal(got, c.want) {
				t.Errorf("got %d token(s) %q, want %q", len(got), got, c.want)
			}
		})
	}
	// The stored login's own commands must not see the token.
	if got := tokensIn(loginEnv(withToken, false, false)); got != nil {
		t.Errorf("loginEnv carries %q", got)
	}
}

func TestProbeLoginWithAToken(t *testing.T) {
	home, now := t.TempDir(), time.Now()
	if err := SaveToken(home, inventedToken, now); err != nil {
		t.Fatal(err)
	}
	if got, err := ProbeLogin(home, false, now); err != nil || !got.LoggedIn || got.Email != "" {
		t.Errorf("new token: %+v, %v", got, err)
	}
	if got, err := ProbeLogin(home, false, now.Add(tokenLife+time.Hour)); err != nil || got.LoggedIn {
		t.Errorf("token past its year: %+v, %v", got, err)
	}
	if err := CheckLoginReadable(home, false); err != nil {
		t.Errorf("readable token: %v", err)
	}
	if err := os.WriteFile(tokenPath(home), []byte(`{"token": "`+inventedToken), 0o600); err != nil {
		t.Fatal(err)
	}
	_, probeErr := ProbeLogin(home, false, now)
	for _, err := range []error{probeErr, CheckLoginReadable(home, false)} {
		if err == nil || strings.Contains(err.Error(), inventedToken) {
			t.Errorf("damaged token file: %v", err)
		}
	}
}

func TestOverlaySkipsInterruptedTokenWrite(t *testing.T) {
	real, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	// An interrupted fsutil.WriteFileAtomic can leave this beside the login.
	name := "." + tokenFile + ".tmp-123456"
	path := filepath.Join(first, name)
	if err := os.WriteFile(path, []byte(inventedToken), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	for _, home := range []string{first, second} {
		spec := OverlaySpec(home)
		spec.Real = real
		spec.LockDir = t.TempDir()
		if _, err := overlay.Sync(spec); err != nil {
			t.Fatal(err)
		}
	}
	for _, home := range []string{real, second} {
		if _, err := os.Lstat(filepath.Join(home, name)); !os.IsNotExist(err) {
			t.Error("interrupted token write escaped its home")
		}
	}
}

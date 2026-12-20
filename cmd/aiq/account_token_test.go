package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/orlenko/aiq/internal/pool"
	"github.com/orlenko/aiq/internal/provider/claude"
	"github.com/orlenko/aiq/internal/state"
	"github.com/orlenko/aiq/internal/testenv"
)

const inventedToken = "invented-token-for-tests-0001"

// withStdin makes s the standard input until the test ends.
func withStdin(t *testing.T, s string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "stdin")
	if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdin
	os.Stdin = f
	t.Cleanup(func() { os.Stdin = saved; f.Close() })
}

func TestTokenFlag(t *testing.T) {
	on := true
	for _, c := range []struct {
		name string
		sub  string
		args []string
		mode *bool
		ok   bool
	}{
		{"add", "add", []string{"claude", "work", "--token-stdin"}, nil, true},
		{"login", "login", []string{"claude/work", "--token-stdin"}, nil, true},
		{"another provider", "add", []string{"codex", "work", "--token-stdin"}, nil, false},
		{"another provider's login", "login", []string{"codex/work", "--token-stdin"}, nil, false},
		{"with a login mode", "login", []string{"claude/work", "--token-stdin"}, &on, false},
		{"with no-login", "add", []string{"claude", "work", "--token-stdin", "--no-login"}, nil, false},
		{"token as the flag's value", "add", []string{"claude", "work", "--token-stdin=" + inventedToken}, nil, false},
		{"token after another flag", "add", []string{"claude", "work", "--token=" + inventedToken}, nil, false},
		{"token as an argument of add", "add", []string{"claude", "work", "--token-stdin", inventedToken}, nil, false},
		{"token as an argument of login", "login", []string{"claude/work", "--token-stdin", inventedToken}, nil, false},
	} {
		rest, token, err := tokenFlag(c.args)
		if err == nil {
			err = checkTokenFlag(c.sub, rest, c.mode, token)
		}
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && strings.Contains(err.Error(), inventedToken) {
			t.Errorf("%s: the error repeats the token: %v", c.name, err)
		}
	}
}

func TestAccountAddWithAToken(t *testing.T) {
	a := renameApp(t)
	a.claudeToken = true

	withStdin(t, "not a token\n")
	if err := a.accountAdd("claude", "work", true); err == nil {
		t.Fatal("a bad token was accepted")
	}
	if _, err := a.st.GetAccount("claude/work"); err == nil {
		t.Fatal("a bad token left an account behind")
	}

	withStdin(t, inventedToken+"\n")
	if err := a.accountAdd("claude", "work", true); err != nil {
		t.Fatal(err)
	}
	acc, err := a.st.GetAccount("claude/work")
	if err != nil {
		t.Fatal(err)
	}
	if !pool.HasCredential(acc) || !claude.HasToken(acc.Home) {
		t.Error("the account has no login")
	}
	u, _, _ := a.st.GetUsage(acc.ID)
	if u.CLILogin != state.LoginIn || pool.CLILoginProblem(acc, u) != "" {
		t.Errorf("recorded login %v, problem %q", u.CLILogin, pool.CLILoginProblem(acc, u))
	}
	for _, name := range []string{"state.db", "state.db-wal", "config.toml"} {
		data, _ := os.ReadFile(filepath.Join(os.Getenv("AIQ_DATA_DIR"), name))
		if strings.Contains(string(data), inventedToken) {
			t.Errorf("%s holds the token", name)
		}
	}

	// A second token replaces the first.
	withStdin(t, inventedToken+"-b")
	if err := a.accountLogin(acc.ID); err != nil {
		t.Fatal(err)
	}
	env := strings.Join((&claude.Provider{}).Env(acc.Home, false, false), "\n")
	if strings.Count(env, "CLAUDE_CODE_OAUTH_TOKEN=") != 1 || !strings.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN="+inventedToken+"-b") {
		t.Error("the new token does not reach the launch")
	}

	if err := a.accountRename(acc.ID, "home", false); err != nil {
		t.Fatal(err)
	}
	if acc, err = a.st.GetAccount("claude/home"); err != nil || !claude.HasToken(acc.Home) {
		t.Errorf("the token did not move with the rename: %v", err)
	}
}

func TestANativeAccountRefusesAToken(t *testing.T) {
	a := renameApp(t)
	a.claudeToken = true
	if err := a.st.AddAccount(state.Account{ID: "claude/real", Provider: "claude", Name: "real", Enabled: true, Native: true, Home: t.TempDir(), CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	withStdin(t, inventedToken)
	if err := a.accountLogin("claude/real"); err == nil {
		t.Error("accepted")
	}
}

// TestTokenAccountEndToEnd runs the real binary against a fake Claude Code:
// the token reaches a launch on its account and no argument, and a browser
// login takes over from it.
func TestTokenAccountEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake CLI is a shell script")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "aiq")
	if out, err := testenv.GoCommand("build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	fakes := filepath.Join(dir, "bin")
	if err := os.Mkdir(fakes, 0o700); err != nil {
		t.Fatal(err)
	}
	// The fake says what it got, and logs in as the CLI does on Linux.
	fake := `#!/bin/sh
case "$1 $2" in
"auth login")
	[ -z "$CLAUDE_CODE_OAUTH_TOKEN" ] || exit 9
	[ ! -e "$FAKE_LOGIN_FAILS" ] || exit 1
	printf '{"claudeAiOauth":{"accessToken":"at","refreshToken":"rt","expiresAt":1}}' >"$CLAUDE_CONFIG_DIR/.credentials.json" ;;
"auth status") echo '{"loggedIn":true,"email":"a@example.com"}' ;;
*) echo "token=$CLAUDE_CODE_OAUTH_TOKEN args=$*" ;;
esac
`
	if err := os.WriteFile(filepath.Join(fakes, "claude"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	fails := filepath.Join(dir, "login-fails")
	data := filepath.Join(dir, "data")
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Stdin = strings.NewReader(stdin)
		cmd.Env = append(os.Environ(), "AIQ_DATA_DIR="+data, "AIQ_CONFIG="+filepath.Join(dir, "config.toml"),
			"PATH="+fakes+string(filepath.ListSeparator)+os.Getenv("PATH"), "FAKE_LOGIN_FAILS="+fails)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := run(inventedToken+"\n", "account", "add", "claude", "work", "--token-stdin")
	if err != nil || strings.Contains(out, inventedToken) {
		t.Fatalf("add: %v\n%s", err, out)
	}
	out, err = run("", "claude", "-p", "hi")
	if err != nil || !strings.Contains(out, "token="+inventedToken+" args=") {
		t.Fatalf("launch: %v\n%s", err, out)
	}
	if _, args, _ := strings.Cut(out, " args="); strings.Contains(args, inventedToken) {
		t.Fatalf("the token is in the arguments: %s", out)
	}
	if runtime.GOOS != "linux" {
		return // the login below is not a plain file elsewhere
	}

	if err := os.WriteFile(fails, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(data, "claude", "work")
	if out, err := run("", "account", "login", "claude/work"); err == nil || !claude.HasToken(home) {
		t.Errorf("failed browser login: err %v, token kept %v\n%s", err, claude.HasToken(home), out)
	}
	if err := os.Remove(fails); err != nil {
		t.Fatal(err)
	}
	if out, err := run("", "account", "login", "claude/work"); err != nil || claude.HasToken(home) {
		t.Errorf("browser login: err %v, token still there %v\n%s", err, claude.HasToken(home), out)
	}
	if out, err := run("", "claude", "-p", "hi"); err != nil || !strings.Contains(out, "token= args=") {
		t.Errorf("launch after a browser login: %v\n%s", err, out)
	}
}

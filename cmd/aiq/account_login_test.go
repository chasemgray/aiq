package main

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/orlenko/aiq/internal/provider/claude"
	"github.com/orlenko/aiq/internal/state"
)

func TestLoginModeFlags(t *testing.T) {
	rest, mode, err := loginModeFlags([]string{"codex", "work", "--device-auth", "--no-login"})
	if err != nil || mode == nil || !*mode || !reflect.DeepEqual(rest, []string{"codex", "work", "--no-login"}) {
		t.Fatalf("device-auth: rest=%v mode=%v err=%v", rest, mode, err)
	}
	rest, mode, err = loginModeFlags([]string{"codex/work", "--browser"})
	if err != nil || mode == nil || *mode || !reflect.DeepEqual(rest, []string{"codex/work"}) {
		t.Fatalf("browser: rest=%v mode=%v err=%v", rest, mode, err)
	}
	if _, mode, err = loginModeFlags([]string{"codex/work"}); err != nil || mode != nil {
		t.Fatalf("no flag: mode=%v err=%v", mode, err)
	}
	if _, _, err = loginModeFlags([]string{"codex/work", "--browser", "--device-auth"}); err == nil {
		t.Fatal("conflicting flags accepted")
	}
}

func TestCheckLoginFlags(t *testing.T) {
	on, off := true, false
	for _, c := range []struct {
		name string
		sub  string
		rest []string
		mode *bool
		ok   bool
	}{
		{"codex add with a mode", "add", []string{"codex", "work"}, &on, true},
		{"codex login with a mode", "login", []string{"codex/work"}, &off, true},
		{"no mode for any provider", "login", []string{"claude/work"}, nil, true},
		{"no-login with no mode", "add", []string{"claude", "work", "--no-login"}, nil, true},
		{"mode on a claude login", "login", []string{"claude/work"}, &on, false},
		{"mode on an agy add", "add", []string{"agy", "work"}, &off, false},
		{"mode and no-login", "add", []string{"codex", "work", "--no-login"}, &on, false},
		{"misspelled flag on add", "add", []string{"codex", "work", "--device-code"}, nil, false},
		{"misspelled flag on login", "login", []string{"codex/work", "--borwser"}, nil, false},
		{"no-login on login", "login", []string{"codex/work", "--no-login"}, nil, false},
		{"too few arguments stay a usage error", "login", nil, &on, true},
		{"no-login in the name position still has a provider", "add", []string{"--no-login", "codex", "work"}, nil, true},
	} {
		if err := checkLoginFlags(c.sub, c.rest, c.mode); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
	}
}

func TestPositionalsSkipFlags(t *testing.T) {
	got := positionals([]string{"--no-login", "codex", "work"})
	if !reflect.DeepEqual(got, []string{"codex", "work"}) {
		t.Fatalf("got %v", got)
	}
}

func TestValidNameRefusesAFlagLookalike(t *testing.T) {
	for _, name := range []string{"--no-login", "-team"} {
		if validName(name) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := validName("team-a"); err != nil {
		t.Error(err)
	}
}

func TestDoctorFlags(t *testing.T) {
	for _, args := range [][]string{nil, {"-v"}, {"--verbose", "--browser"}, {"--device-auth"}} {
		if _, err := doctorLoginMode(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	for _, args := range [][]string{{"--borwser"}, {"extra"}, {"--browser", "--device-auth"}} {
		if _, err := doctorLoginMode(args); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
	on, off := true, false
	for _, c := range []struct {
		mode *bool
		want string
	}{{nil, ""}, {&on, " --device-auth"}, {&off, " --browser"}} {
		if got := loginModeFlag(c.mode); got != c.want {
			t.Errorf("loginModeFlag = %q, want %q", got, c.want)
		}
	}
}

func TestLoginHintIDIsQuotedForTheShell(t *testing.T) {
	if got := shellQuote("codex/a&b"); got == "codex/a&b" {
		t.Fatalf("%s would run as two commands", got)
	}
}

func TestLoginCommandRepeatsTheModeForCodexOnly(t *testing.T) {
	on := true
	a := &app{codexDeviceAuth: &on}
	if got := a.loginCommand(state.Account{ID: "codex/work", Provider: "codex"}); got != "aiq account login codex/work --device-auth" {
		t.Errorf("codex: %s", got)
	}
	if got := a.loginCommand(state.Account{ID: "claude/work", Provider: "claude"}); got != "aiq account login claude/work" {
		t.Errorf("claude: %s", got)
	}
}

func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	defer func() { os.Stderr = orig }()
	fn()
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestAdoptGrantIdentityUpdatesAndChecksCLILogin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("AIQ_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))
	a, err := openApp()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()

	now := time.Now()
	accA := state.Account{
		ID:       "claude/a",
		Provider: "claude",
		Name:     "a",
		Identity: "b@example.com", // stale poll grant identity from another account
		Enabled:  true,
		Home:     filepath.Join(root, "a"),
	}
	accB := state.Account{
		ID:       "claude/b",
		Provider: "claude",
		Name:     "b",
		Identity: "b@example.com",
		Enabled:  true,
		Home:     filepath.Join(root, "b"),
	}
	if err := a.st.AddAccount(accA); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AddAccount(accB); err != nil {
		t.Fatal(err)
	}
	a.st.SetCLILogin(accA.ID, true, "a@example.com", now)

	// Re-authorizing as a@example.com matches the CLI login: identity updates
	// immediately and no bogus mismatch or duplicate warning is emitted.
	stderr := captureStderr(t, func() {
		a.adoptGrantIdentity(accA, &claude.Usage{Identity: "a@example.com"})
	})
	if stderr != "" {
		t.Errorf("unexpected stderr when grant matches CLI login: %q", stderr)
	}
	got, err := a.st.GetAccount(accA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Identity != "a@example.com" {
		t.Errorf("Identity = %q, want a@example.com", got.Identity)
	}

	// Authorizing as b@example.com disagrees with the CLI login and duplicates
	// claude/b: both warnings fire and the duplicate warning suggests authorize.
	stderr = captureStderr(t, func() {
		a.adoptGrantIdentity(got, &claude.Usage{Identity: "b@example.com"})
	})
	if !strings.Contains(stderr, "Claude Code in claude/a is logged in as a@example.com but the poll grant belongs to b@example.com") {
		t.Errorf("missing CLI-vs-grant warning: %q", stderr)
	}
	if !strings.Contains(stderr, "claude/a and claude/b are both b@example.com") || !strings.Contains(stderr, "aiq account authorize claude/a") {
		t.Errorf("missing duplicate authorize warning: %q", stderr)
	}
	got, err = a.st.GetAccount(accA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Identity != "b@example.com" {
		t.Errorf("Identity = %q, want b@example.com", got.Identity)
	}
}

func TestWarnDuplicateIdentityUsesProvidedIdentityAndCommand(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("AIQ_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("AIQ_CONFIG", filepath.Join(root, "config.toml"))
	a, err := openApp()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()

	accA := state.Account{ID: "claude/a", Provider: "claude", Name: "a", Identity: "b@example.com", Enabled: true, Home: filepath.Join(root, "a")}
	accB := state.Account{ID: "claude/b", Provider: "claude", Name: "b", Identity: "b@example.com", Enabled: true, Home: filepath.Join(root, "b")}
	if err := a.st.AddAccount(accA); err != nil {
		t.Fatal(err)
	}
	if err := a.st.AddAccount(accB); err != nil {
		t.Fatal(err)
	}

	// Logging in as a@example.com when stale acc.Identity is b@example.com must
	// not trigger a bogus duplicate warning against claude/b.
	if stderr := captureStderr(t, func() { a.warnDuplicateIdentity(accA, "a@example.com", "login") }); stderr != "" {
		t.Errorf("unexpected duplicate warning for non-duplicate login: %q", stderr)
	}
	// Logging in as b@example.com does trigger the warning with `login`.
	stderr := captureStderr(t, func() { a.warnDuplicateIdentity(accA, "b@example.com", "login") })
	if !strings.Contains(stderr, "aiq account login claude/a") {
		t.Errorf("expected login redo hint, got: %q", stderr)
	}
}

func TestChangedGrantReplacesOnlyMatchingAccountQuota(t *testing.T) {
	for _, tc := range []struct {
		name           string
		moved, changed bool
	}{
		{name: "new grant"}, {name: "home changed", moved: true}, {name: "different grant won", changed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AIQ_DATA_DIR", t.TempDir())
			a, err := openApp()
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			acc := state.Account{ID: "claude/test", Provider: "claude", Name: "test", Home: t.TempDir(), Identity: "old@example.org"}
			if err := a.st.AddAccount(acc); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			if err := a.st.SetCLILogin(acc.ID, true, "new@example.org", now); err != nil {
				t.Fatal(err)
			}
			if err := a.st.SetUsageMeta(acc.ID, "previous", 2, "", now); err != nil {
				t.Fatal(err)
			}
			if err := a.st.SetExtraUsage(acc.ID, &state.ExtraUsage{Enabled: true, BalanceMinor: 100}); err != nil {
				t.Fatal(err)
			}
			if err := a.st.ReplaceWindows(acc.ID, "aiq", []state.Window{{Key: "old", Kind: state.KindWeekly, UsedPct: 10}}); err != nil {
				t.Fatal(err)
			}
			cur := acc
			cur.Priority = 7
			if tc.moved {
				cur.Home = t.TempDir()
			}
			if tc.changed {
				cur.Identity = "other@example.org"
			}
			if err := a.st.UpdateAccount(cur); err != nil {
				t.Fatal(err)
			}
			err = a.adoptGrantIdentity(acc, &claude.Usage{Identity: "new@example.org", Plan: "new", Windows: []state.Window{{Key: "short", Kind: state.KindShort, UsedPct: 100}}})
			reject := tc.moved || tc.changed
			if (err != nil) != reject {
				t.Fatalf("grant result: %v", err)
			}
			got, err := a.st.GetAccount(acc.ID)
			if err != nil || got.Home != cur.Home || got.Priority != 7 {
				t.Fatal("lost account edits", err)
			}
			ws, err := a.st.ListWindows(acc.ID)
			if err != nil || len(ws) != 1 {
				t.Fatal("windows", err)
			}
			u, ok, err := a.st.GetUsage(acc.ID)
			if err != nil || !ok || u.CLIIdentity != "new@example.org" || u.CLILogin != state.LoginIn {
				t.Fatal("lost CLI login", err)
			}
			if reject {
				if got.Identity != cur.Identity || ws[0].Key != "old" || u.Extra == nil || u.ResetCredits != 2 {
					t.Fatal("changed a different grant")
				}
			} else if got.Identity != "new@example.org" || ws[0].Key != "short" || ws[0].UsedPct != 100 || u.Plan != "new" || u.Extra != nil || u.ResetCredits != 0 {
				t.Fatal("new identity retained previous grant data")
			}
		})
	}
}

func TestGrantAuthorizationAfterDaemonPoll(t *testing.T) {
	for _, tc := range []struct {
		name, identity        string
		moved, native, accept bool
	}{
		{name: "same grant", identity: "new@example.org", accept: true},
		{name: "same grant different case", identity: "NEW@example.org", accept: true},
		{name: "another grant", identity: "other@example.org"},
		{name: "replacement home", identity: "new@example.org", moved: true},
		{name: "changed native mode", identity: "new@example.org", native: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AIQ_DATA_DIR", t.TempDir())
			a, err := openApp()
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			acc := state.Account{ID: "claude/test", Provider: "claude", Name: "test", Home: t.TempDir(), Identity: "old@example.org"}
			dup := state.Account{ID: "claude/dup", Provider: "claude", Name: "dup", Home: t.TempDir(), Identity: "new@example.org"}
			for _, account := range []state.Account{acc, dup} {
				if err := a.st.AddAccount(account); err != nil {
					t.Fatal(err)
				}
			}
			// Authorization still holds acc while the daemon commits first.
			current := acc
			if tc.moved {
				current.Home = t.TempDir()
			}
			current.Native = tc.native
			if err := a.st.UpdateAccount(current); err != nil {
				t.Fatal(err)
			}
			windows := []state.Window{{Key: "short", Kind: state.KindShort, UsedPct: 100}}
			if err := a.st.SaveClaudePoll(current, tc.identity, "aiq", windows, state.Usage{ResetCredits: 2}); err != nil {
				t.Fatal(err)
			}
			warning := captureStderr(t, func() {
				err = a.adoptGrantIdentity(acc, &claude.Usage{Identity: dup.Identity})
			})
			if (err == nil) != tc.accept || strings.Contains(warning, "aiq account authorize claude/test") != tc.accept {
				t.Fatalf("authorization result %v, duplicate warning %q", err, warning)
			}
			got, err := a.st.GetAccount(acc.ID)
			if err != nil || got.Identity != tc.identity || got.Home != current.Home || got.Native != current.Native {
				t.Fatal("changed account", err)
			}
			ws, err := a.st.ListWindows(acc.ID)
			if err != nil || len(ws) != 1 || ws[0].UsedPct != 100 {
				t.Fatal("changed daemon windows", err)
			}
			u, ok, err := a.st.GetUsage(acc.ID)
			if err != nil || !ok || u.ResetCredits != 2 {
				t.Fatal("changed daemon credits", err)
			}
		})
	}
}

func TestGrantRetryUsesOriginalHome(t *testing.T) {
	for _, tc := range []struct {
		name          string
		moved, native bool
	}{
		{name: "unchanged"}, {name: "replaced home", moved: true}, {name: "native changed", native: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AIQ_DATA_DIR", t.TempDir())
			a, err := openApp()
			if err != nil {
				t.Fatal(err)
			}
			defer a.close()
			acc := state.Account{ID: "claude/retry", Provider: "claude", Name: "retry", Home: t.TempDir()}
			cur := acc
			cur.Native = tc.native
			if tc.moved {
				cur.Home = t.TempDir()
			}
			if err := a.st.AddAccount(cur); err != nil {
				t.Fatal(err)
			}
			if _, err := a.grantRetryAccount(acc); (err != nil) != (tc.moved || tc.native) {
				t.Fatalf("retry validation returned %v", err)
			}
		})
	}
}

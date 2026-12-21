package main

import (
	"strings"
	"testing"
	"time"

	"github.com/orlenko/aiq/internal/selector"
	"github.com/orlenko/aiq/internal/state"
)

func TestFormatLaunchBannerPlain(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.Local)
	acc := state.Account{
		ID:       "claude/claude2",
		Provider: "claude",
		Name:     "claude2",
		Identity: "person@example.com",
	}
	ws := []state.Window{
		{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 99, ResetsAt: now.Add(4*24*time.Hour + 17*time.Hour).Unix()},
	}
	got := formatLaunchBanner(acc, "person@example.com", "draining for reset credit", ws, "", now, false)
	if !strings.HasPrefix(got, "aiq  claude/claude2 (person@example.com) · weekly 99% (") {
		t.Errorf("unexpected banner: %q", got)
	}
	if !strings.HasSuffix(got, ") · draining for reset credit") {
		t.Errorf("missing pick reason in banner: %q", got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Errorf("plain banner should not contain ANSI escapes: %q", got)
	}

	// Account whose name already matches its email should not repeat it in parens.
	accNamed := state.Account{
		ID:       "claude/person@example.org",
		Provider: "claude",
		Name:     "person@example.org",
		Identity: "person@example.org",
	}
	wsShort := []state.Window{
		{Label: "Session", Kind: state.KindShort, UsedPct: 12, ResetsAt: now.Add(3 * time.Hour).Unix()},
		{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 5, ResetsAt: now.Add(20 * time.Hour).Unix()},
	}
	got = formatLaunchBanner(accNamed, "person@example.org", "perishability score 28.8", wsShort, "", now, false)
	want := "aiq  claude/person@example.org · 5h 12% (in 3h), weekly 5% (in 20h) · perishability score 28.8"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestFormatLaunchBannerStyled(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.Local)
	acc := state.Account{ID: "claude/claude2", Provider: "claude", Name: "claude2"}
	ws := []state.Window{{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 99, ResetsAt: now.Add(2 * time.Hour).Unix()}}
	got := formatLaunchBanner(acc, "person@example.com", "draining for reset credit", ws, "", now, true)
	if !strings.Contains(got, "\x1b[1;36maiq\x1b[0m") {
		t.Errorf("missing styled aiq prefix: %q", got)
	}
	if !strings.Contains(got, "\x1b[31m99%\x1b[0m") {
		t.Errorf("expected red color for 99%% usage: %q", got)
	}
	if !strings.Contains(got, "\x1b[36mdraining for reset credit\x1b[0m") {
		t.Errorf("expected cyan highlight for reset credit drain reason: %q", got)
	}
}

func TestDescribePick(t *testing.T) {
	cases := []struct {
		name string
		pol  selector.Policy
		res  selector.Result
		want string
	}{
		{
			name: "forced account",
			pol:  selector.Policy{ForceID: "claude/a"},
			res:  selector.Result{ID: "claude/a"},
			want: "--account",
		},
		{
			name: "reset credit ready beats sticky",
			pol:  selector.Policy{Sticky: true, AffinityID: "claude/a"},
			res:  selector.Result{ID: "claude/a", Ranked: []selector.Ranked{{ID: "claude/a", ResetCreditReady: true, Score: 6.1}}},
			want: "draining for reset credit",
		},
		{
			name: "workspace pinned",
			pol:  selector.Policy{Sticky: true, AffinityID: "claude/a"},
			res:  selector.Result{ID: "claude/a", Pinned: true, Ranked: []selector.Ranked{{ID: "claude/a", Score: 12.0}}},
			want: "workspace pinned",
		},
		{
			name: "most perishable",
			pol:  selector.Policy{Sticky: true, AffinityID: "claude/b"},
			res:  selector.Result{ID: "claude/a", Ranked: []selector.Ranked{{ID: "claude/a", Score: 28.8}}},
			want: "perishability score 28.8",
		},
		{
			name: "extra usage",
			pol:  selector.Policy{},
			res:  selector.Result{ID: "claude/a", Ranked: []selector.Ranked{{ID: "claude/a", Rung: selector.RungExtra}}},
			want: "extra usage",
		},
	}
	for _, tc := range cases {
		if got := describePick(tc.pol, tc.res); got != tc.want {
			t.Errorf("%s: describePick = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestLaunchBannerPrivacyAndScope(t *testing.T) {
	a, err := openApp()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	acc := state.Account{ID: "claude/banner", Name: "banner", Provider: "claude", Home: t.TempDir(), Identity: "person@example.org"}
	if err := a.st.AddAccount(acc); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	ws := []state.Window{
		{Key: "all", Label: "Weekly", Kind: state.KindWeekly, UsedPct: 11},
		{Key: "old", Label: "Expired", Kind: state.KindShort, UsedPct: 100, ResetsAt: now.Unix()},
		{Key: "one", Label: "One", Kind: state.KindWeekly, Scope: "one", UsedPct: 20},
		{Key: "two", Label: "Two", Kind: state.KindWeekly, Scope: "two", UsedPct: 30},
	}
	if err := a.st.ReplaceWindows(acc.ID, "manual", ws); err != nil {
		t.Fatal(err)
	}
	tier := 1
	for _, tc := range []struct {
		name                string
		flags               runFlags
		show                bool
		label, want, absent string
	}{
		{"terminal default", runFlags{}, true, "", "person@example.org", "two 30%"},
		{"label replaces identity", runFlags{modelScope: "two"}, true, "Local", "Local", "person@example.org"},
		{"redirected override", runFlags{modelScope: "two"}, false, "Local", "two 30%", "one 20%"},
		{"redirected none", runFlags{modelScope: "none"}, false, "", "weekly 11%", "one 20%"},
		{"unscoped tier", runFlags{modelTier: &tier}, false, "", "weekly 11%", "one 20%"},
		{"scoped tier", runFlags{modelTier: &tier, modelScope: "two"}, false, "", "two 30%", "one 20%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a.cfg.Display.Labels[acc.ID] = tc.label
			got := a.launchBanner(acc, "", tc.flags.launchScope("one"), now, tc.show, false)
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.absent) || strings.Contains(got, "expired") || (!tc.show && (strings.Contains(got, "Local") || strings.Contains(got, acc.Identity))) {
				t.Errorf("unexpected banner %q", got)
			}
		})
	}
}

func TestLaunchBannerAffinityFallsThrough(t *testing.T) {
	for _, tc := range []struct {
		used   float64
		pinned bool
	}{{20, true}, {98, false}} {
		p := selector.Policy{Now: time.Now(), AffinityID: "claude/a", Sticky: true, SwitchPct: 90}
		res, err := selector.Select(p, []selector.Candidate{{ID: p.AffinityID, Enabled: true, HasCredential: true, Windows: []state.Window{{Kind: state.KindShort, UsedPct: tc.used}}}})
		if err != nil {
			t.Fatal(err)
		}
		if (describePick(p, res) == "workspace pinned") != tc.pinned {
			t.Errorf("usage %v, reason %q", tc.used, describePick(p, res))
		}
	}
}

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
		Identity: "cgray@urbansky.com",
	}
	ws := []state.Window{
		{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 99, ResetsAt: now.Add(4*24*time.Hour + 17*time.Hour).Unix()},
	}
	got := formatLaunchBanner(acc, "cgray@urbansky.com", "draining for reset credit", ws, "", now, false)
	if !strings.HasPrefix(got, "aiq  claude/claude2 (cgray@urbansky.com) · weekly 99% (") {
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
		ID:       "claude/cgray@urbansky.ai",
		Provider: "claude",
		Name:     "cgray@urbansky.ai",
		Identity: "cgray@urbansky.ai",
	}
	wsShort := []state.Window{
		{Label: "Session", Kind: state.KindShort, UsedPct: 12, ResetsAt: now.Add(3 * time.Hour).Unix()},
		{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 5, ResetsAt: now.Add(20 * time.Hour).Unix()},
	}
	got = formatLaunchBanner(accNamed, "cgray@urbansky.ai", "most perishable (28.8/h)", wsShort, "", now, false)
	want := "aiq  claude/cgray@urbansky.ai · 5h 12% (in 3h), weekly 5% (in 20h) · most perishable (28.8/h)"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestFormatLaunchBannerStyled(t *testing.T) {
	now := time.Date(2026, 12, 21, 14, 0, 0, 0, time.Local)
	acc := state.Account{ID: "claude/claude2", Provider: "claude", Name: "claude2"}
	ws := []state.Window{{Label: "Weekly", Kind: state.KindWeekly, UsedPct: 99, ResetsAt: now.Add(2 * time.Hour).Unix()}}
	got := formatLaunchBanner(acc, "cgray@urbansky.com", "draining for reset credit", ws, "", now, true)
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
			res:  selector.Result{ID: "claude/a", Ranked: []selector.Ranked{{ID: "claude/a", Score: 12.0}}},
			want: "workspace pinned",
		},
		{
			name: "most perishable",
			pol:  selector.Policy{Sticky: true, AffinityID: "claude/b"},
			res:  selector.Result{ID: "claude/a", Ranked: []selector.Ranked{{ID: "claude/a", Score: 28.8}}},
			want: "most perishable (28.8/h)",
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

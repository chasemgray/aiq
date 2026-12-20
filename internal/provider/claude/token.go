package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/orlenko/aiq/internal/fsutil"
)

// `claude setup-token` prints a long-lived token for a machine where the
// browser login does not work, and Claude Code reads it from this variable.
// A token account keeps the token in its own home, and Env adds it to that
// account's launches only.
const (
	tokenEnvVar = "CLAUDE_CODE_OAUTH_TOKEN"
	tokenFile   = ".aiq-claude-token.json" // .aiq- keeps it out of the overlay sync
	// tokenLife is how long `claude setup-token` says a token works.
	tokenLife = 365 * 24 * time.Hour
)

// storedToken is the token file's shape. The token does not say when it was
// made, so its age counts from when it was added.
type storedToken struct {
	Token   string `json:"token"`
	AddedAt int64  `json:"added_at"` // unix seconds
}

func tokenPath(home string) string { return filepath.Join(home, tokenFile) }

// HasToken reports whether the home logs in with a stored token.
func HasToken(home string) bool {
	_, err := os.Stat(tokenPath(home))
	return err == nil
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9._~+/=-]{20,}$`)

// CheckToken trims what surrounds a pasted token and refuses what cannot be
// one. Its errors never quote the input.
func CheckToken(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", errors.New("no token on standard input")
	case strings.HasPrefix(s, "sk-ant-api"):
		return "", errors.New("that is an Anthropic API key; a Claude account needs the token `claude setup-token` prints")
	case !tokenRe.MatchString(s):
		return "", errors.New("that does not look like a token from `claude setup-token`: it must be one line with no spaces")
	}
	return s, nil
}

// SaveToken stores a token CheckToken accepted as the home's login.
func SaveToken(home, token string, now time.Time) error {
	data, err := json.Marshal(storedToken{Token: token, AddedAt: now.Unix()})
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(tokenPath(home), append(data, '\n'))
}

// DeleteToken removes the home's token, so its Claude Code login counts again.
func DeleteToken(home string) error {
	if err := os.Remove(tokenPath(home)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// loadToken returns the home's token. ok is false when it has none; a file
// that cannot be read or parsed is an error, which never quotes its content.
func loadToken(home string) (t storedToken, ok bool, err error) {
	data, err := os.ReadFile(tokenPath(home))
	if errors.Is(err, os.ErrNotExist) {
		return t, false, nil
	}
	if err != nil {
		return t, false, err
	}
	if json.Unmarshal(data, &t) != nil || t.Token == "" {
		return storedToken{}, false, fmt.Errorf("cannot parse %s", tokenPath(home))
	}
	return t, true, nil
}

func (t storedToken) expired(now time.Time) bool {
	return now.After(time.Unix(t.AddedAt, 0).Add(tokenLife))
}

// parentToken is the token aiq gave the session this process runs in, or "".
// It belongs to that session's account, never to one launched from it.
func parentToken() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		return ""
	}
	t, _, _ := loadToken(dir)
	return t.Token
}

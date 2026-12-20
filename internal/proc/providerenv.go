package proc

import (
	"crypto/sha256"
	"fmt"
	"os"
)

const (
	claudeToken       = "CLAUDE_CODE_OAUTH_TOKEN"
	claudeTokenMarker = "AIQ_CLAUDE_TOKEN_SHA256"
)

// WithClaudeToken marks the value aiq supplied at launch. The parent session
// may outlive rotation or deletion of its token file. A fingerprint lets us
// recognize the original value without storing another copy of the secret.
func WithClaudeToken(env []string, token string) []string {
	return append(env, claudeToken+"="+token, claudeTokenMarker+"="+tokenFingerprint(token))
}

func tokenFingerprint(token string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(token)))
}

// ProviderEnv starts a new provider launch without the parent account's
// setup token. Explicit auth inheritance can keep a caller-supplied override,
// including one set inside a token session. Never forward the parent marker.
func ProviderEnv(inheritAuthEnv bool) []string {
	token := os.Getenv(claudeToken)
	if !inheritAuthEnv || token == "" || os.Getenv(claudeTokenMarker) == tokenFingerprint(token) {
		return SanitizeEnv(os.Environ(), claudeTokenMarker, claudeToken)
	}
	return SanitizeEnv(os.Environ(), claudeTokenMarker)
}

package backend

import "strings"

// cliAuthErrorMarkers mirror isCliAuthError in src/lib/cli-auth.ts.
var cliAuthErrorMarkers = []string{
	"not logged in",
	"please run /login",
	"not authenticated",
	"authentication required",
	"auth required",
	"login required",
	"please log in",
	"please login",
	"unauthorized",
	"token expired",
	"session expired",
	"to authenticate",
	"to log in again",
	"to login again",
	"run `claude`",
	"run `codex`",
	"run `opencode`",
	"run `devin`",
	"run `agy`",
	"run `muse login`",
	"run `kiro-cli login`",
	"run `copilot login`",
	"launch the cli without arguments to sign in",
}

// IsCLIAuthError reports a backend error that means the CLI is not logged in.
func IsCLIAuthError(message string) bool {
	lower := strings.ToLower(message)
	for _, marker := range cliAuthErrorMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return strings.Contains(lower, "isn't available in this environment") && strings.Contains(lower, "login")
}

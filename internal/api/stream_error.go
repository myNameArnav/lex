package api

import (
	"regexp"
	"strings"

	"lex/internal/store"
)

// addressRe finds addresses in ffmpeg's messages, to the next space: a
// provider's address may hold quotes, and hiding too much is harmless.
var addressRe = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S*`)

const hiddenAddress = "(address hidden)"

// streamError is the last line of what ffmpeg wrote about a live channel,
// without the channel's address: providers put the account's name and
// password in it, and viewers and the log get these messages.
func streamError(stderr string, st store.TVStream) string {
	msg := lastLine(stderr)
	if st.URL != "" {
		// First as a whole: it may hold spaces.
		msg = strings.ReplaceAll(msg, st.URL, "x://")
	}
	msg = addressRe.ReplaceAllString(msg, hiddenAddress)
	// "<address>: Server returned 403": the reason is enough.
	return strings.TrimSpace(strings.TrimPrefix(msg, hiddenAddress+" "))
}

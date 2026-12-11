package soloist

import "strings"

// Soloist may print account identifiers and authentication material. Publish
// only the fact that Spotify rejected pairing, never the originating log line.
type pairingLog struct {
	pending  string
	notified bool
	notify   func()
}

func (l *pairingLog) Write(chunk []byte) (int, error) {
	if l.notified {
		return len(chunk), nil
	}
	l.pending += string(chunk)
	for {
		line, tail, found := strings.Cut(l.pending, "\n")
		if !found {
			break
		}
		l.pending = tail
		line = strings.ToLower(line)
		mentionsKey := strings.Contains(line, "api key") || strings.Contains(line, "api-key")
		if strings.Contains(line, "session_access_denied") ||
			strings.Contains(line, "login failed") && mentionsKey {
			l.notified = true
			l.pending = ""
			l.notify()
			break
		}
	}
	if len(l.pending) > 64<<10 {
		l.pending = ""
	}
	return len(chunk), nil
}

package main

import (
	"bufio"
	"bytes"
	"errors"
	"strings"
	"testing"

	"term-player/internal/spotify"
)

func TestUsageTermsRequireAnExplicitYes(t *testing.T) {
	for _, answer := range []string{"y\n", "Yes\r\n", "no\n", "\n", ""} {
		var printed bytes.Buffer
		err := acceptTerms(bufio.NewReader(strings.NewReader(answer)), &printed)
		wantAccepted := answer == "y\n" || answer == "Yes\r\n"
		if (err == nil) != wantAccepted || !strings.Contains(printed.String(), "Terminal Player terms of use") {
			t.Fatalf("answer %q gave error %v and terms output %t", answer, err, strings.Contains(printed.String(), "Terminal Player terms of use"))
		}
	}
}

func TestStartupResumesInterruptedSpotifySignIn(t *testing.T) {
	saved := spotify.Token{Refresh: "saved-refresh"}
	fresh := spotify.Token{Refresh: "fresh-refresh"}
	storageErr := errors.New("Credential Manager unavailable")
	for _, scenario := range []struct {
		name      string
		stored    spotify.Token
		loadErr   error
		want      spotify.Token
		wantErr   error
		wantRenew bool
	}{
		{name: "settings saved before sign-in finished", want: fresh, wantRenew: true},
		{name: "stored sign-in needs replacing", loadErr: spotify.ErrSignIn, want: fresh, wantRenew: true},
		{name: "existing sign-in is reused", stored: saved, want: saved},
		{name: "storage error is surfaced", loadErr: storageErr, wantErr: storageErr},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			renewed := false
			token, err := loadStartupToken(
				func() (spotify.Token, error) { return scenario.stored, scenario.loadErr },
				func() (spotify.Token, error) {
					renewed = true
					return fresh, nil
				},
			)
			if renewed != scenario.wantRenew || token != scenario.want || !errors.Is(err, scenario.wantErr) {
				t.Fatalf("renewed = %t, session matches = %t, error = %v", renewed, token == scenario.want, err)
			}
		})
	}
}

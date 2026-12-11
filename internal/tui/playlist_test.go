package tui

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"term-player/internal/soloist"
	"term-player/internal/spotify"
)

type playlistTestLibrary struct {
	testLibrary
	member          playlistTrack
	checks          []playlistTrack
	adds            []playlistTrack
	checkErr        error
	authorized      bool
	authorizeCalled int
}

func (a *playlistTestLibrary) PlaylistTrackPage(_ context.Context, id, track string) (int, bool, error) {
	target := playlistTrack{id, track}
	a.checks = append(a.checks, target)
	return 0, target == a.member, a.checkErr
}

func (a *playlistTestLibrary) AddPlaylistTrack(_ context.Context, id, track string) (bool, error) {
	if !a.authorized {
		return false, spotify.ErrPlaylistEditAccess
	}
	target := playlistTrack{id, track}
	a.adds = append(a.adds, target)
	a.member = target
	return true, nil
}

func (a *playlistTestLibrary) AuthorizePlaylistEdits(_ context.Context, open func(string) error) error {
	a.authorizeCalled++
	if err := open("https://accounts.spotify.com/authorize"); err != nil {
		return err
	}
	a.authorized = true
	return nil
}

const testPlaylistID = "37i9dQZF1DXcBWIGoYBM5M"
const recommendedTrackURI = "spotify:track:2JRo0gjbX4GrCqBYdRohoo"

func smartPlaylistEvent(t *testing.T) soloist.Event {
	t.Helper()
	var event soloist.Event
	if err := json.Unmarshal([]byte(`{
		"type":"playback_state","status":"playing","is_active":true,
		"item":{"uri":"`+recommendedTrackURI+`","decorations":{"identity":{"name":"Recommended song"}}},
		"context":{"uri":"spotify:playlist:`+testPlaylistID+`","decorations":{"identity":{"name":"Evening mix"}}},
		"options":{"shuffle":true,"modes":{"context_enhancement":"RECOMMENDATION"}}
	}`), &event); err != nil {
		t.Fatal(err)
	}
	return event
}

func TestSmartShuffleQuickAddTargetsThePlayingPlaylist(t *testing.T) {
	api := &playlistTestLibrary{}
	var browserOpened bool
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error {
		browserOpened = true
		return nil
	})
	m.connection = ""
	m.views = append(m.views, libraryView{item: spotify.Item{Kind: spotify.Playlist, ID: "another-playlist"}})
	m.width, m.height = 28, 12
	label := func() string { return ansi.Strip(strings.Join(m.frame(time.Now()).lines, "\n")) }
	apply(m, m.onPlayer(smartPlaylistEvent(t)))
	for _, text := range []string{"Outside playlist", "p Add", "s Shuffle [Smart]", "← Previous", "→ Next"} {
		if !strings.Contains(label(), text) {
			t.Fatalf("compact player is missing %q:\n%s", text, label())
		}
	}
	apply(m, m.key("p"))
	if !browserOpened || api.authorizeCalled != 1 || len(api.adds) != 0 || !strings.Contains(label(), "Outside playlist") {
		t.Fatalf("first use should obtain access and leave the playlist untouched:\n%s", label())
	}
	cmd := m.key("p")
	if cmd == nil || m.key("p") != nil {
		t.Fatal("pressing p twice during the same add should schedule one write")
	}
	apply(m, cmd)
	want := playlistTrack{testPlaylistID, recommendedTrackURI}
	if len(api.adds) != 1 || api.adds[0] != want || !strings.Contains(label(), "In playlist") || strings.Contains(label(), "p Add") {
		t.Fatalf("quick add did not update the playing playlist: %v\n%s", api.adds, label())
	}
	if m.key("p") != nil {
		t.Fatal("a track already in the playlist should have no add command")
	}
	if len(api.checks) != 2 || api.checks[0] != want || api.checks[1] != want {
		t.Fatalf("unexpected membership checks: %v", api.checks)
	}
}

func TestSmartShuffleMembershipIgnoresStaleAndRestrictedChecks(t *testing.T) {
	api := &playlistTestLibrary{}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	event := smartPlaylistEvent(t)
	apply(m, m.onPlayer(event))
	previousCheck := m.playlist.checkID
	api.checkErr = errors.New("Spotify restricts track access for this playlist")
	apply(m, m.onPlayer(soloist.Event{
		Type: "context_changed", Context: soloist.Entity{URI: "spotify:playlist:4aawyAB9vmqN3uQ7FjRGTy"},
	}))
	apply(m, m.handle(playlistCheckResult{id: previousCheck, contains: true}))
	if label := m.playlistLabel(80); label != "Playlist status unknown" {
		t.Fatalf("restricted playlist should have unknown membership even after an old response: %q", label)
	}
	apply(m, m.key("p"))
	if len(api.adds) != 0 || api.authorizeCalled != 0 || m.notice != api.checkErr.Error() {
		t.Fatal("unknown membership should only retry the check")
	}
	apply(m, m.onPlayer(soloist.Event{Type: "options_changed", Options: soloist.Options{Shuffle: true}}))
	if label := m.playlistLabel(80); label != "" {
		t.Fatalf("normal shuffle should clear the playlist marker: %q", label)
	}
}

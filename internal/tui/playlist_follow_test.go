package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/soloist"
	"term-player/internal/spotify"
)

func TestPlayingPlaylistFollowsTrackChangesAndKeepsManualSelection(t *testing.T) {
	api := &testLibrary{}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", nil)
	m.paired, m.connection = true, ""
	m.width, m.height = 28, 12
	playlist := spotify.Item{Kind: spotify.Playlist, ID: testPlaylistID, URI: "spotify:playlist:" + testPlaylistID, Title: "Evening mix", Playable: true}
	first := testTrack("2JRo0gjbX4GrCqBYdRohoo", "First song", 0)
	second := testTrack("6rqhFgbbKwnb9MLmUQDhG6", "Second song", 1)
	m.views = append(m.views, libraryView{
		item: playlist, page: spotify.Page{Items: []spotify.Item{first, second}, Next: -1},
	})
	apply(m, m.onPlayer(soloist.Event{
		Type: "playback_state", Active: true, Status: "playing",
		Item: soloist.Entity{URI: second.URI}, Context: soloist.Entity{URI: playlist.URI},
	}))
	assertTrack := func(want string) {
		t.Helper()
		if got := m.selected(m.rows()).item.URI; got != want {
			t.Fatalf("cursor selected %q, want %q", got, want)
		}
	}
	assertTrack(second.URI)
	view := ansi.Strip(strings.Join(m.frame(time.Now()).lines, "\n"))
	if !strings.Contains(view, "› Second song") {
		t.Fatalf("the selection arrow should be visible on the playing song:\n%s", view)
	}

	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp})))
	apply(m, m.onPlayer(soloist.Event{Type: "position_sync"}))
	apply(m, m.onPlayer(soloist.Event{Type: "track_changed", Item: soloist.Entity{URI: second.URI}}))
	assertTrack(first.URI)

	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp})))
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab})))
	apply(m, m.onPlayer(soloist.Event{Type: "track_changed", Item: soloist.Entity{URI: first.URI}}))
	if m.library().cursor != 0 {
		t.Fatal("auto-follow should wait while Queue hides the playlist")
	}
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyTab})))
	assertTrack(first.URI)

	apply(m, m.onPlayer(soloist.Event{Type: "context_changed", Context: soloist.Entity{URI: "spotify:playlist:4aawyAB9vmqN3uQ7FjRGTy"}}))
	apply(m, m.onPlayer(soloist.Event{Type: "track_changed", Item: soloist.Entity{URI: second.URI}}))
	assertTrack(first.URI)
}

type playlistFollowTestLibrary struct {
	pagedPlaylistLibrary
	trackPage    int
	locationURIs []string
}

func (a *playlistFollowTestLibrary) PlaylistTrackPage(_ context.Context, _, track string) (int, bool, error) {
	a.locationURIs = append(a.locationURIs, track)
	return a.trackPage, true, nil
}

func TestPlaylistFollowLoadsThePlayingPageUnlessTheUserMoves(t *testing.T) {
	for _, name := range []string{"follow", "manual move"} {
		t.Run(name, func(t *testing.T) {
			playlist := spotify.Item{Kind: spotify.Playlist, ID: testPlaylistID, URI: "spotify:playlist:" + testPlaylistID, Playable: true}
			first := testTrack("0000000000000000000001", "First song", 0)
			current := testTrack("0000000000000000000002", "Current song", 50)
			relinked := testTrack("0000000000000000000003", "Current song", 50)
			relinked.LinkedFromURI = current.URI
			api := &playlistFollowTestLibrary{
				pagedPlaylistLibrary: pagedPlaylistLibrary{pagesAtOffset: map[int]spotify.Page{
					0:  {Items: []spotify.Item{first}, Next: 50},
					50: {Items: []spotify.Item{relinked}, Offset: 50, Previous: 0, Next: -1},
				}},
				trackPage: 50,
			}
			m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", nil)
			m.active, m.track = true, current
			m.playbackContext.URI = playlist.URI
			m.views = append(m.views, libraryView{item: playlist, page: api.pagesAtOffset[0]})
			pending := m.followPlayingPlaylist()
			if pending == nil || m.library().page.Offset != 0 {
				t.Fatal("loading a later track page should leave the current page visible")
			}
			result := pending()
			if name == "manual move" {
				apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown})))
			}
			apply(m, m.handle(result))
			selected := m.selected(m.rows()).item.URI
			if name == "manual move" {
				if selected != first.URI || m.library().page.Offset != 0 {
					t.Fatalf("a late lookup overrode manual browsing: %q on page %d", selected, m.library().page.Offset)
				}
				return
			}
			if selected != relinked.URI || m.library().page.Offset != 50 ||
				!slices.Equal(api.seenOffsets, []int{50}) || !slices.Equal(api.locationURIs, []string{current.URI}) {
				t.Fatalf("did not select the playing row on its later page: %q, page %d, requests %v", selected, m.library().page.Offset, api.seenOffsets)
			}
			apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyUp})))
			apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter})))
			if m.library().page.Offset != 0 || !slices.Equal(api.seenOffsets, []int{50, 0}) {
				t.Fatal("choosing Previous page should stay there until the song changes")
			}
		})
	}
}

func TestOutsideSmartShuffleTrackLeavesPlaylistCursorInPlace(t *testing.T) {
	api := &playlistTestLibrary{}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", nil)
	first := testTrack("6rqhFgbbKwnb9MLmUQDhG6", "Playlist song", 0)
	m.views = append(m.views, libraryView{
		item:   spotify.Item{Kind: spotify.Playlist, ID: testPlaylistID, URI: "spotify:playlist:" + testPlaylistID, Playable: true},
		page:   spotify.Page{Items: []spotify.Item{first}, Next: 50},
		cursor: 1,
	})
	apply(m, m.onPlayer(smartPlaylistEvent(t)))
	if m.selected(m.rows()).item.URI != first.URI || len(api.checks) != 1 || !strings.Contains(m.playlistLabel(80), "Outside playlist") {
		t.Fatalf("a recommendation outside the playlist should leave the cursor in place: %d, %v", m.library().cursor, api.checks)
	}
}

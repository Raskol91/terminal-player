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

func TestHomeSearchAcceptsKeyboardInputAndPlaysSelectedTrack(t *testing.T) {
	song := testTrack("track1", "Quiet Lights", 0)
	followups := []string{"spotify:track:track2", "spotify:track:track3"}
	api := &testLibrary{
		searchPage: spotify.Page{Items: []spotify.Item{song}, Next: -1},
		artistURIs: followups,
	}
	engine := &testSpeaker{}
	m := newModel(t.Context(), api, engine, "Terminal Player test", func(string) error { return nil })
	m.paired = true
	home := ansi.Strip(strings.Join(m.frame(time.Now()).lines, "\n"))
	if !strings.Contains(home, "Search Spotify") || !strings.Contains(home, "/ Search") {
		t.Fatalf("Home should show the search entry point: %s", home)
	}
	apply(m, m.key("/"))
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: 'q', Text: "q"})))
	apply(m, m.handle(tea.PasteMsg{Content: "uiet Lights"}))
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter})))
	if api.query != "quiet Lights" || m.searchEditor != nil || m.selected(m.rows()).item.URI != song.URI {
		t.Fatalf("search did not submit the typed query: %q", api.query)
	}
	apply(m, m.key("enter"))
	if api.artistSeed.URI != song.URI || !slices.Equal(api.start.URIs, append([]string{song.URI}, followups...)) {
		t.Fatalf("search playback should place the selected track first, followed by the artist: %+v", api.start)
	}
	apply(m, m.onPlayer(soloist.Event{Type: "device_changed", Active: true}))
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyRight})))
	if len(engine.commands) != 1 || engine.commands[0].Name != "skip_next" {
		t.Fatal("Right should continue through the Spotify playback queue")
	}
	apply(m, m.key("esc"))
	if len(m.views) != 1 {
		t.Fatal("Escape should return from Home search to Home")
	}
}

type pagedPlaylistLibrary struct {
	testLibrary
	pagesAtOffset map[int]spotify.Page
	seenOffsets   []int
}

func TestPlaylistEnterStartsTheHighlightedTrackAfterThePlaylistChanges(t *testing.T) {
	for _, name := range []string{"direct track", "relinked track"} {
		t.Run(name, func(t *testing.T) {
			first := testTrack("2JRo0gjbX4GrCqBYdRohoo", "First song", 0)
			highlighted := testTrack("6rqhFgbbKwnb9MLmUQDhG6", "Highlighted song", 1)
			next := testTrack("0000000000000000000003", "Song below it", 2)
			playlistURI := "spotify:playlist:" + testPlaylistID
			storedURI := highlighted.URI
			if name == "relinked track" {
				storedURI = "spotify:track:0000000000000000000004"
				highlighted.LinkedFromURI = storedURI
			}
			api := &testLibrary{}
			m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", nil)
			m.paired = true
			m.views = append(m.views, libraryView{
				item:   spotify.Item{Kind: spotify.Playlist, ID: testPlaylistID, URI: playlistURI, Playable: true},
				page:   spotify.Page{Items: []spotify.Item{first, highlighted, next}, Next: -1},
				cursor: 1,
			})
			apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown})))
			if got := m.selected(m.rows()).item.URI; got != highlighted.URI {
				t.Fatalf("Down highlighted %q, want %q", got, highlighted.URI)
			}
			apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter})))
			start := api.start
			if start.Context != playlistURI || start.Offset == nil {
				t.Fatalf("Enter should start playback in the original playlist: %+v", start)
			}

			// Spotify resolves this offset against a newer playlist: the first
			// song has been removed since the displayed page was loaded.
			currentOrder := []string{storedURI, next.URI}
			position := slices.Index(currentOrder, start.Offset.URI)
			if start.Offset.Index != nil {
				position = *start.Offset.Index
			}
			if position < 0 || position >= len(currentOrder) {
				t.Fatalf("playback offset did not identify any song: %+v", start.Offset)
			}
			if got := currentOrder[position]; got != storedURI {
				t.Fatalf("Enter started %q instead of the highlighted track %q", got, storedURI)
			}
		})
	}
}

func (a *pagedPlaylistLibrary) List(_ context.Context, _ spotify.Item, offset int) (spotify.Page, error) {
	a.seenOffsets = append(a.seenOffsets, offset)
	return a.pagesAtOffset[offset], nil
}

func TestPlaylistSearchScansAllPagesAndPlaysTheMatchInItsPlaylist(t *testing.T) {
	laterTrack := testTrack("late", "Night Drive", 55)
	laterTrack.Artist = "June Static"
	api := &pagedPlaylistLibrary{pagesAtOffset: map[int]spotify.Page{
		0:  {Items: []spotify.Item{testTrack("early", "Morning", 0)}, Next: 50},
		50: {Items: []spotify.Item{laterTrack}, Next: -1},
	}}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	m.paired = true
	playlist := spotify.Item{Kind: spotify.Playlist, Title: "All Songs", URI: "spotify:playlist:example", Playable: true}
	m.views = append(m.views, libraryView{item: playlist, page: api.pagesAtOffset[0], cursor: 1})
	apply(m, m.key("/"))
	apply(m, m.handle(tea.PasteMsg{Content: "JUNE drive"}))
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter})))
	if len(api.seenOffsets) != 2 || api.seenOffsets[1] != 50 || len(m.rows()) != 1 {
		t.Fatalf("search should find exactly one match beyond the first page: offsets %v, rows %v", api.seenOffsets, m.rows())
	}
	apply(m, m.key("enter"))
	if api.start.Context != playlist.URI || api.start.Offset == nil || api.start.Offset.URI != laterTrack.URI ||
		api.start.Offset.Index != nil || api.artistSeed.URI != "" {
		t.Fatalf("search lost the playlist context or selected track: %+v", api.start)
	}
	apply(m, m.key("esc"))
	if len(m.views) != 2 || m.library().item.URI != playlist.URI || m.library().cursor != 1 {
		t.Fatal("Escape should restore the playlist and its selection")
	}
}

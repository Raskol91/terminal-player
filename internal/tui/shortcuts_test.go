package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/spotify"
)

type shortcutLibrary struct {
	testLibrary
	queue           []string
	queueDevice     string
	saved           []string
	libraryAccess   bool
	permissionCalls int
}

func (a *shortcutLibrary) AddToQueue(_ context.Context, device, uri string) error {
	a.queueDevice = device
	a.queue = append(a.queue, uri)
	return nil
}

func (a *shortcutLibrary) SaveLibraryTrack(_ context.Context, uri string) error {
	if !a.libraryAccess {
		return spotify.ErrLibraryEditAccess
	}
	a.saved = append(a.saved, uri)
	return nil
}

func (a *shortcutLibrary) AuthorizeLibraryEdits(_ context.Context, open func(string) error) error {
	a.permissionCalls++
	if err := open("https://accounts.spotify.com/authorize"); err != nil {
		return err
	}
	a.libraryAccess = true
	return nil
}

func TestQueueShortcutUsesTheHighlightedSong(t *testing.T) {
	api := &shortcutLibrary{}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	nowPlaying := testTrack("2JRo0gjbX4GrCqBYdRohoo", "Now Playing", 0)
	highlighted := testTrack("6rqhFgbbKwnb9MLmUQDhG6", "Selected Song", 1)
	m.paired, m.active, m.connection, m.track, m.status = true, true, "", nowPlaying, "playing"
	m.width, m.height = 28, 12
	m.views = append(m.views, libraryView{
		search: &librarySearch{catalog: true, query: "selected"},
		page:   spotify.Page{Items: []spotify.Item{nowPlaying, highlighted}, Next: -1},
		cursor: 1,
	})
	lines := m.frame(time.Now()).lines
	view := ansi.Strip(strings.Join(lines, "\n"))
	for _, label := range []string{"e Queue", "l Like", "› Selected Song", "s Shuffle", "→ Next"} {
		if !strings.Contains(view, label) || len(lines) > m.height {
			t.Fatalf("compact player should fit the selection and %q:\n%s", label, view)
		}
	}

	key := tea.KeyPressMsg(tea.Key{Code: 'e', Text: "e"})
	command := m.handle(key)
	if command == nil || m.handle(key) != nil {
		t.Fatal("adding once should leave a single queue request in flight")
	}
	apply(m, command)
	if !slices.Equal(api.queue, []string{highlighted.URI}) || api.queueDevice != m.deviceName || api.start.Context != "" || len(api.start.URIs) != 0 {
		t.Fatalf("queueing should target only the highlighted song on this player: %v, %q", api.queue, api.queueDevice)
	}
	if m.track.URI != nowPlaying.URI || !strings.Contains(m.notice, "Added to Queue") {
		t.Fatalf("adding should keep the current track and confirm the request: %q, %q", m.track.URI, m.notice)
	}
}

func TestLikeShortcutKeepsTheOriginalTrackWhileWaitingForConsent(t *testing.T) {
	api := &shortcutLibrary{}
	browserOpened := false
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error {
		browserOpened = true
		return nil
	})
	m.connection = ""
	original := testTrack("2JRo0gjbX4GrCqBYdRohoo", "First Song", 0)
	next := testTrack("6rqhFgbbKwnb9MLmUQDhG6", "Next Song", 1)
	m.track = original
	key := tea.KeyPressMsg(tea.Key{Code: 'l', Text: "l"})
	save := m.handle(key)
	if save == nil {
		t.Fatal("l should save the current song")
	}
	authorize := m.handle(save())
	if authorize == nil || !strings.Contains(m.banner(), "Approve Liked Songs") || len(api.saved) != 0 {
		t.Fatal("first use should ask for permission before saving")
	}
	m.track = next
	apply(m, authorize)
	if !browserOpened || !slices.Equal(api.saved, []string{original.URI}) || !strings.Contains(m.notice, original.Title) {
		t.Fatalf("consent should save the original selection: %v, notice %q", api.saved, m.notice)
	}

	apply(m, m.handle(key))
	if !slices.Equal(api.saved, []string{original.URI, next.URI}) || api.permissionCalls != 1 {
		t.Fatalf("subsequent saves should reuse the grant: %v, %d prompts", api.saved, api.permissionCalls)
	}
}

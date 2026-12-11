package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/soloist"
)

func TestQueueScrollsAndPlaysTheHighlightedTrack(t *testing.T) {
	api, engine := &testLibrary{}, &testSpeaker{}
	m := newModel(t.Context(), api, engine, "Terminal Player test", func(string) error { return nil })
	m.paired, m.active, m.connection = true, true, ""
	m.width, m.height = 32, 12
	var entries []soloist.QueueEntry
	var uris []string
	for i := 1; i <= 12; i++ {
		item := soloist.Entity{URI: fmt.Sprintf("spotify:track:%022d", i)}
		item.Decorations.Identity.Name = fmt.Sprintf("Song %02d", i)
		entries = append(entries, soloist.QueueEntry{UID: fmt.Sprint(i), Item: item})
		uris = append(uris, item.URI)
	}

	apply(m, m.key("tab"))
	if len(engine.commands) != 1 || engine.commands[0].Name != "get_queue" || engine.commands[0].Limit != 0 {
		t.Fatalf("Queue should request all upcoming entries: %+v", engine.commands)
	}
	apply(m, m.onPlayer(soloist.Event{Type: "queue_changed", Upcoming: entries}))
	for range 8 {
		apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown})))
	}
	view := ansi.Strip(strings.Join(m.frame(time.Now()).lines, "\n"))
	for _, label := range []string{"Queue · 12 upcoming", "› Song 09", "Enter Play"} {
		if !strings.Contains(view, label) {
			t.Fatalf("Queue should scroll beyond the first screen and show %q:\n%s", label, view)
		}
	}
	apply(m, m.handle(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter})))
	if !m.queueView || api.artistSeed.URI != "" || !slices.Equal(api.start.URIs, uris[8:]) {
		t.Fatalf("Enter should play the highlighted song followed by the remaining queue: %+v", api.start)
	}

	apply(m, m.onPlayer(soloist.Event{Type: "queue_changed", Upcoming: entries[5:]}))
	if m.queueCursor != 3 {
		t.Fatalf("refresh moved selection away from Song 09: %d", m.queueCursor)
	}

	m.playbackContext.URI = "spotify:playlist:37i9dQZF1DXcBWIGoYBM5M"
	m.queue[m.queueCursor].Source = "context"
	apply(m, m.key("enter"))
	if api.start.Context != m.playbackContext.URI || api.start.Offset == nil ||
		api.start.Offset.URI != uris[8] || api.start.Offset.Index != nil || len(api.start.URIs) != 0 {
		t.Fatalf("a queued playlist track should play in its original context: %+v", api.start)
	}
}

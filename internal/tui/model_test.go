package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/soloist"
	"term-player/internal/spotify"
)

type testLibrary struct {
	pages      map[spotify.Kind]spotify.Page
	searchPage spotify.Page
	query      string
	artistSeed spotify.Item
	artistURIs []string
	start      spotify.Start
	name       string
}

func (a *testLibrary) List(_ context.Context, item spotify.Item, _ int) (spotify.Page, error) {
	return a.pages[item.Kind], nil
}

func (a *testLibrary) Search(_ context.Context, query string, _ int) (spotify.Page, error) {
	a.query = query
	return a.searchPage, nil
}

func (a *testLibrary) ArtistFollowups(_ context.Context, seed spotify.Item) []string {
	a.artistSeed = seed
	return a.artistURIs
}

func (a *testLibrary) Track(context.Context, string) (spotify.Item, error) {
	return spotify.Item{}, nil
}

func (a *testLibrary) Play(_ context.Context, name string, start spotify.Start) error {
	a.name, a.start = name, start
	return nil
}

func (*testLibrary) AddToQueue(context.Context, string, string) error { return nil }
func (*testLibrary) SaveLibraryTrack(context.Context, string) error   { return nil }
func (*testLibrary) AuthorizeLibraryEdits(context.Context, func(string) error) error {
	return nil
}

func (*testLibrary) PlaylistTrackPage(context.Context, string, string) (int, bool, error) {
	return 0, false, nil
}
func (*testLibrary) AddPlaylistTrack(context.Context, string, string) (bool, error) {
	return false, nil
}
func (*testLibrary) AuthorizePlaylistEdits(context.Context, func(string) error) error {
	return nil
}

type testSpeaker struct{ commands []soloist.Command }

func (*testSpeaker) Events() <-chan soloist.Event { return nil }

func (s *testSpeaker) Send(_ context.Context, commands ...soloist.Command) error {
	s.commands = append(s.commands, commands...)
	return nil
}

func apply(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, nested := range batch {
			apply(m, nested)
		}
		return
	}
	apply(m, m.handle(msg))
}

func testTrack(id, title string, position int) spotify.Item {
	return spotify.Item{Kind: spotify.Track, URI: "spotify:track:" + id, Title: title, Playable: true, Position: position, DurationMS: 278000}
}

func TestLibraryKeysAndVisibleTransport(t *testing.T) {
	liked := []spotify.Item{testTrack("first", "Evening Signal", 0), testTrack("second", "Half Light", 1), testTrack("third", "North Line", 2)}
	api := &testLibrary{pages: map[spotify.Kind]spotify.Page{spotify.LikedSongs: {Items: liked, Next: -1}}}
	engine := &testSpeaker{}
	m := newModel(t.Context(), api, engine, "Terminal Player test", func(string) error { return nil })
	apply(m, m.onPlayer(soloist.Event{Type: "auth_state", LoggedIn: true}))
	engine.commands = nil
	apply(m, m.key("enter"))
	apply(m, m.key("down"))
	apply(m, m.key("tab"))
	apply(m, m.key("tab"))
	if got := m.selected(m.rows()).title; got != "Half Light" {
		t.Fatalf("returning from Queue lost selection: %s", got)
	}
	engine.commands = nil
	apply(m, m.key("enter"))
	if len(api.start.URIs) != 2 || api.start.URIs[0] != liked[1].URI || api.name != "Terminal Player test" {
		t.Fatalf("wrong start request: %+v on %s", api.start, api.name)
	}

	m.active, m.status, m.track = true, "playing", liked[1]
	apply(m, m.key("left"))
	apply(m, m.key("right"))
	apply(m, m.key("space"))
	apply(m, m.key("s"))
	want := []string{"skip_prev", "skip_next", "pause", "set_shuffle"}
	if len(engine.commands) != len(want) {
		t.Fatalf("wrong number of playback commands: %+v", engine.commands)
	}
	for index, name := range want {
		if engine.commands[index].Name != name {
			t.Fatalf("wanted %s, got %+v", name, engine.commands[index])
		}
	}
	if m.options.Shuffle {
		t.Fatal("the UI changed shuffle before receiving playback state")
	}
	apply(m, m.onPlayer(soloist.Event{Type: "options_changed", Options: soloist.Options{Shuffle: true}}))
	m.width, m.height = 34, 12
	lines := m.frame(time.Now()).lines
	if len(lines) > m.height {
		t.Errorf("compact frame has %d lines, fits %d", len(lines), m.height)
	}
	view := ansi.Strip(strings.Join(lines, "\n"))
	for _, label := range []string{"← Previous", "→ Next", "s Shuffle [On]", "› Half Light", "Enter Play"} {
		if !strings.Contains(view, label) {
			t.Errorf("compact view is missing %q:\n%s", label, view)
		}
	}
}

func TestSmartShuffleStatusAndOffCommand(t *testing.T) {
	speaker := &testSpeaker{}
	m := newModel(t.Context(), &testLibrary{}, speaker, "Terminal Player test", func(string) error { return nil })
	m.paired, m.active = true, true
	var event soloist.Event
	if err := json.Unmarshal([]byte(`{"type":"options_changed","options":{"shuffle":true,"repeat":"off","modes":{"context_enhancement":"RECOMMENDATION"}}}`), &event); err != nil {
		t.Fatal(err)
	}
	apply(m, m.onPlayer(event))
	label := func() string { return ansi.Strip(strings.Join(m.frame(time.Now()).lines, "\n")) }
	if !strings.Contains(label(), "s Shuffle [Smart]") {
		t.Fatal("the player should display Spotify's recommendation shuffle mode")
	}
	apply(m, m.key("S"))
	if len(speaker.commands) != 1 || speaker.commands[0].Name != "set_shuffle" ||
		speaker.commands[0].Enabled == nil || *speaker.commands[0].Enabled {
		t.Fatal("the shuffle key should request that Soloist turn shuffle off")
	}
	if !strings.Contains(label(), "s Shuffle [Smart]") {
		t.Fatal("the label should wait for Spotify's updated state")
	}
	apply(m, m.onPlayer(soloist.Event{Type: "options_changed", Options: soloist.Options{Shuffle: false, Modes: event.Options.Modes}}))
	if !strings.Contains(label(), "s Shuffle [Off]") {
		t.Fatal("a shuffle-off snapshot should clear the Smart Shuffle label")
	}
}

func TestCollectionPlaybackPaths(t *testing.T) {
	api := &testLibrary{pages: map[spotify.Kind]spotify.Page{
		spotify.Album:    {Items: []spotify.Item{testTrack("third", "Third", 2)}, Next: -1},
		spotify.Playlist: {Limited: true},
	}}
	m := newModel(t.Context(), api, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	m.paired = true
	m.views = append(m.views, libraryView{item: spotify.Item{Kind: spotify.Album, URI: "spotify:album:original", Playable: true}})
	apply(m, m.load(0))
	apply(m, m.key("down"))
	apply(m, m.key("enter"))
	if api.start.Context != "spotify:album:original" || api.start.Offset == nil || api.start.Offset.Index == nil || *api.start.Offset.Index != 2 {
		t.Fatalf("album start lost original context: %+v", api.start)
	}
	m.views[1] = libraryView{item: spotify.Item{Kind: spotify.Playlist, URI: "spotify:playlist:followed", Playable: true}}
	apply(m, m.load(0))
	if rows := m.rows(); len(rows) != 1 || rows[0].title != "Play playlist" {
		t.Fatalf("wrong restricted playlist actions: %+v", rows)
	}
	apply(m, m.key("enter"))
	if api.start.Context != "spotify:playlist:followed" || api.start.Offset != nil {
		t.Fatalf("expected whole playlist playback: %+v", api.start)
	}
}

func TestCoverSizeAndStaleArtwork(t *testing.T) {
	m := newModel(t.Context(), &testLibrary{}, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	m.sixel, m.paired, m.active, m.status = true, true, true, "playing"
	m.connection = ""
	m.track = testTrack("first", "A track", 0)
	m.coverKey = "new"
	newCover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	apply(m, m.handle(coverResult{key: "old", image: newCover}))
	if m.cover != nil {
		t.Fatal("a stale download became the current cover")
	}
	apply(m, m.handle(coverResult{key: "new", image: newCover}))
	compact := m.frame(time.Now())
	apply(m, m.key("a"))
	large := m.frame(time.Now())
	if len(compact.images) == 0 || len(large.images) == 0 || compact.images[0].width >= large.images[0].width {
		t.Fatal("cover shortcut did not expand the cover")
	}
	apply(m, m.key("?"))
	if got := m.frame(time.Now()).images; len(got) == 0 || got[0].key != "new" {
		t.Fatal("help should keep the cover visible")
	}
	var output bytes.Buffer
	screen := &screen{output: &output}
	if err := screen.draw(compact, 80, 25); err != nil || !strings.Contains(output.String(), "\x1bP0;1q") {
		t.Fatalf("screen did not write a Sixel cover: %v", err)
	}
	output.Reset()
	apply(m, m.onPlayer(soloist.Event{Type: "disconnected", Message: "Soloist disconnected"}))
	if err := screen.draw(m.frame(time.Now()), 80, 25); err != nil || !strings.Contains(output.String(), "\x1b[2J") {
		t.Fatalf("screen did not clear the old cover on disconnect: %v", err)
	}
}

func TestPlaybackTimerLeavesSixelArtInPlace(t *testing.T) {
	m := newModel(t.Context(), &testLibrary{}, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	m.sixel, m.active, m.status = true, true, "playing"
	m.coverKey, m.cover = "album-cover", image.NewRGBA(image.Rect(0, 0, 32, 32))
	m.track = testTrack("first", "First track", 0)
	m.track.Artist, m.track.Album = "The artist", "The album"
	m.expanded = true
	now := time.Now()
	m.anchor, m.speed = now, 1
	var output bytes.Buffer
	terminal := &screen{output: &output}
	if err := terminal.draw(m.frame(now), m.width, m.height); err != nil {
		t.Fatal(err)
	}
	if paints := strings.Count(output.String(), "\x1bP0;1q"); paints != 2 {
		t.Fatalf("expected the cover and Spotify wordmark, drew %d images", paints)
	}
	output.Reset()
	if err := terminal.draw(m.frame(now.Add(time.Second)), m.width, m.height); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); !strings.Contains(got, "00:01") || strings.Contains(got, "\x1bP") ||
		strings.Contains(got, "\x1b[2K") || strings.Contains(got, "\x1b[2J") {
		t.Fatalf("timer should write only the text beside the cover, got %q", got)
	}
	output.Reset()
	m.track.Title = "次"
	if err := terminal.draw(m.frame(now.Add(time.Second)), m.width, m.height); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); !strings.Contains(got, "次") || !strings.HasSuffix(got, strings.Repeat(" ", len("First track")-2)) ||
		strings.Contains(got, "\x1bP") || strings.Contains(got, "\x1b[2K") {
		t.Fatalf("a shorter title should erase its old text between the images, got %q", got)
	}
	output.Reset()
	m.coverKey = "another-cover"
	if err := terminal.draw(m.frame(now.Add(time.Second)), m.width, m.height); err != nil {
		t.Fatal(err)
	}
	if got := output.String(); !strings.Contains(got, "\x1b[2J") || strings.Count(got, "\x1bP0;1q") != 2 {
		t.Fatal("replacing a cover should clear the old artwork and repaint once")
	}
}

func TestPairingRejectionRemainsVisibleUntilConnected(t *testing.T) {
	m := newModel(t.Context(), &testLibrary{}, &testSpeaker{}, "Terminal Player test", func(string) error { return nil })
	failure := "Spotify rejected Soloist pairing. Check the key."
	apply(m, m.onPlayer(soloist.Event{Type: "auth_state"}))
	apply(m, m.onPlayer(soloist.Event{Type: "pairing_rejected", Message: failure}))
	apply(m, m.onPlayer(soloist.Event{Type: "auth_state"}))
	if got := m.banner(); got != failure {
		t.Fatalf("pairing rejection was lost: %q", got)
	}
	apply(m, m.onPlayer(soloist.Event{Type: "auth_state", LoggedIn: true}))
	if got := m.banner(); got != "" {
		t.Fatalf("successful login left a pairing banner: %q", got)
	}
}

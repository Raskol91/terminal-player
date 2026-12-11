package tui

import (
	"context"
	"image"
	"net/url"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"term-player/internal/soloist"
	"term-player/internal/spotify"
)

type libraryAPI interface {
	List(context.Context, spotify.Item, int) (spotify.Page, error)
	Search(context.Context, string, int) (spotify.Page, error)
	ArtistFollowups(context.Context, spotify.Item) []string
	Track(context.Context, string) (spotify.Item, error)
	Play(context.Context, string, spotify.Start) error
	AddToQueue(context.Context, string, string) error
	SaveLibraryTrack(context.Context, string) error
	AuthorizeLibraryEdits(context.Context, func(string) error) error
	PlaylistTrackPage(context.Context, string, string) (int, bool, error)
	AddPlaylistTrack(context.Context, string, string) (bool, error)
	AuthorizePlaylistEdits(context.Context, func(string) error) error
}

type speakerAPI interface {
	Send(context.Context, ...soloist.Command) error
	Events() <-chan soloist.Event
}

type libraryView struct {
	item          spotify.Item
	search        *librarySearch
	page          spotify.Page
	offset        int
	cursor        int
	top           int
	request       uint64
	loading       bool
	err           error
	followedTrack string
}

type model struct {
	ctx        context.Context
	api        libraryAPI
	speaker    speakerAPI
	deviceName string
	open       func(string) error
	screen     *screen
	measure    func() (int, int)

	width, height int
	cellW, cellH  int
	sixel         bool
	probed        bool
	light         bool
	expanded      bool
	help          bool
	helpScroll    int
	queueView     bool
	queueCursor   int
	queueTop      int
	views         []libraryView
	requestID     uint64
	cancelLoad    context.CancelFunc
	searchEditor  *searchEditor
	queue         []soloist.QueueEntry
	connection    string
	notice        string
	paired        bool
	active        bool
	transportBusy bool
	starting      bool
	enqueuing     bool
	liking        bool
	authorizing   editPermission

	track       spotify.Item
	status      string
	position    int
	anchor      time.Time
	speed       float64
	volume      int
	options     soloist.Options
	cover       image.Image
	coverKey    string
	coverFailed bool

	playbackContext soloist.Entity
	playlist        playlistState
	playlistFollow  playlistFollow
}

func newModel(ctx context.Context, api libraryAPI, speaker speakerAPI, device string, open func(string) error) *model {
	return &model{
		ctx: ctx, api: api, speaker: speaker, deviceName: device, open: open,
		width: 80, height: 25, cellW: 7, cellH: 14, status: "idle", options: soloist.Options{Repeat: "off"},
		views: []libraryView{{}}, connection: "Starting Soloist…",
	}
}

type playerEvent soloist.Event
type tick time.Time
type pageResult struct {
	id   uint64
	page spotify.Page
	err  error
}
type trackResult struct {
	uri  string
	item spotify.Item
	err  error
}
type coverResult struct {
	key   string
	image image.Image
	err   error
}
type commandResult struct {
	err      error
	playback bool
}
type playResult struct{ err error }
type openResult struct{ err error }

func (m *model) Init() tea.Cmd { return tea.Batch(m.listen(), nextTick()) }

func nextTick() tea.Cmd {
	return tea.Tick(300*time.Millisecond, func(now time.Time) tea.Msg { return tick(now) })
}

func (m *model) listen() tea.Cmd {
	return func() tea.Msg {
		select {
		case event, more := <-m.speaker.Events():
			if more {
				return playerEvent(event)
			}
		case <-m.ctx.Done():
		}
		return nil
	}
}

func (m *model) View() tea.View { return tea.NewView(strings.Join(m.frame(time.Now()).lines, "\n")) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	cmd := m.handle(msg)
	if m.screen != nil {
		if err := m.screen.draw(m.frame(time.Now()), m.width, m.height); err != nil {
			m.screen.err = err
			return m, tea.Quit
		}
	}
	return m, cmd
}

func (m *model) handle(msg tea.Msg) tea.Cmd {
	switch value := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resize(value.Width, value.Height)
	case tick:
		if m.measure != nil {
			width, height := m.measure()
			return tea.Batch(m.resize(width, height), nextTick())
		}
		return nextTick()
	case uv.PrimaryDeviceAttributesEvent:
		for _, attribute := range value {
			if attribute == 4 && !m.sixel {
				m.sixel = true
				return m.loadCover()
			}
		}
	case uv.CellSizeEvent:
		if value.Width > 0 && value.Width <= 100 && value.Height > 0 && value.Height <= 100 {
			m.cellW, m.cellH = value.Width, value.Height
		}
	case tea.BackgroundColorMsg:
		m.light = !value.IsDark()
	case tea.KeyPressMsg:
		if m.searchEditor != nil {
			return tea.Batch(m.editSearch(value), m.followPlayingPlaylist())
		}
		return tea.Batch(m.key(value.String()), m.followPlayingPlaylist())
	case tea.PasteMsg:
		if m.searchEditor != nil {
			m.searchEditor.insert(clean(value.Content))
		}
	case playerEvent:
		return tea.Batch(m.onPlayer(soloist.Event(value)), m.listen())
	case pageResult:
		view := m.library()
		if value.id == view.request {
			m.cancelLoad = nil
			view.page, view.loading, view.err = value.page, false, value.err
			view.cursor, view.top = 0, 0
			return m.followPlayingPlaylist()
		}
	case trackResult:
		if value.uri == m.track.URI && value.err == nil {
			if m.track.Title == "" {
				m.track.Title = value.item.Title
			}
			if m.track.Artist == "" {
				m.track.Artist = value.item.Artist
			}
			if m.track.Album == "" {
				m.track.Album = value.item.Album
			}
			if m.track.Cover == "" {
				m.track.Cover = value.item.Cover
			}
			if m.track.DurationMS == 0 {
				m.track.DurationMS = value.item.DurationMS
			}
			return m.loadCover()
		}
	case coverResult:
		if value.key == m.coverKey {
			m.cover, m.coverFailed = value.image, value.err != nil
		}
	case commandResult:
		if value.playback {
			m.transportBusy = false
		}
		if value.err != nil {
			m.notice = value.err.Error()
		}
	case playResult:
		m.starting = false
		if value.err != nil {
			m.notice = value.err.Error()
		} else if m.queueView && m.paired {
			return m.queryQueue()
		}
	case queueAddResult:
		return m.finishQueueAdd(value)
	case likeResult:
		return m.finishLike(value)
	case playlistCheckResult:
		if value.id == m.playlist.checkID {
			m.playlist.cancelCheck = nil
			m.playlist.contains, m.playlist.pageOffset, m.playlist.err = value.contains, value.offset, value.err
			return m.followPlayingPlaylist()
		}
	case playlistFollowResult:
		m.finishPlaylistFollow(value)
	case playlistAddResult:
		return m.finishPlaylistAdd(value)
	case playlistAuthorizationResult:
		m.authorizing = noEditPermission
		if value.err != nil {
			m.notice = value.err.Error()
		} else {
			m.notice = "Playlist access granted. Press p to add"
			return m.checkPlaylist(m.playlist.target)
		}
	case openResult:
		if value.err != nil {
			m.notice = "Could not open Spotify in your browser"
		}
	}
	return nil
}

func (m *model) resize(width, height int) tea.Cmd {
	if width <= 0 || height <= 0 || (m.probed && m.width == width && m.height == height) {
		return nil
	}
	m.width, m.height = width, height
	if !m.probed {
		m.probed = true
		return tea.Batch(tea.Raw("\x1b[c\x1b[16t"), tea.RequestBackgroundColor)
	}
	return tea.Raw("\x1b[16t")
}

func (m *model) onPlayer(event soloist.Event) tea.Cmd {
	now := time.Now()
	var cmd tea.Cmd
	switch event.Type {
	case "connected":
		m.connection = "Checking Spotify pairing…"
	case "auth_state":
		m.paired = event.LoggedIn
		if m.paired {
			m.connection = ""
			return m.queryQueue()
		}
		m.clearPlayback()
		if m.connection == "" || m.connection == "Checking Spotify pairing…" || m.connection == "Starting Soloist…" {
			m.connection = "In Spotify Devices, select " + m.deviceName + " on this network"
		}
	case "pairing_rejected":
		if !m.paired {
			m.connection = event.Message
		}
	case "disconnected", "helper_error":
		m.clearPlayback()
		m.connection = event.Message
	case "device_changed":
		m.active = event.Active
		if !event.Active {
			m.position = m.positionAt(now)
			m.speed, m.status = 0, "idle"
			m.playbackContext = soloist.Entity{}
			m.replaceQueue(nil)
			cmd = m.setTrack(soloist.Entity{})
		}
	case "playback_state":
		m.active, m.status, m.volume = event.Active, event.Status, event.Volume
		m.options = event.Options
		m.syncPosition(event.Position, now)
		if event.Active {
			m.playbackContext = event.Context
			cmd = m.setTrack(event.Item)
		} else {
			m.playbackContext = soloist.Entity{}
			m.replaceQueue(nil)
			cmd = m.setTrack(soloist.Entity{})
		}
	case "context_changed":
		m.playbackContext = event.Context
	case "playback_changed":
		m.position, m.anchor = m.positionAt(now), now
		m.status = event.Status
		if event.Status == "playing" && m.speed == 0 {
			m.speed = 1
		}
	case "track_changed":
		if m.track.URI != event.Item.URI {
			m.position, m.anchor = 0, now
		}
		cmd = m.setTrack(event.Item)
		if m.queueView && m.active && m.paired {
			cmd = tea.Batch(cmd, m.queryQueue())
		}
	case "position_sync":
		m.syncPosition(event.Position, now)
	case "volume_changed":
		m.volume = event.Volume
	case "options_changed":
		m.options = event.Options
	case "queue_changed":
		m.replaceQueue(event.Upcoming)
	case "error":
		if event.Message != "" {
			m.notice = "Soloist: " + event.Message
		}
	}
	return tea.Batch(cmd, m.syncPlaylist(), m.followPlayingPlaylist())
}

func (m *model) clearPlayback() {
	m.paired, m.active = false, false
	m.replaceQueue(nil)
	m.status, m.speed = "idle", 0
	m.position, m.volume = 0, 0
	m.options = soloist.Options{Repeat: "off"}
	m.playbackContext = soloist.Entity{}
	m.setTrack(soloist.Entity{})
}

func (m *model) syncPosition(position soloist.Position, now time.Time) {
	m.position, m.anchor, m.speed = position.MS, now, position.Speed
	if position.TimestampMS > 0 && m.status == "playing" && m.speed > 0 {
		age := now.Sub(time.UnixMilli(position.TimestampMS))
		if age > 0 && age < 10*time.Second {
			m.position += int(float64(age.Milliseconds()) * m.speed)
		}
	}
}

func (m *model) positionAt(now time.Time) int {
	position := m.position
	if m.status == "playing" && !m.anchor.IsZero() {
		position += int(float64(now.Sub(m.anchor).Milliseconds()) * m.speed)
	}
	if m.track.DurationMS > 0 {
		position = min(position, m.track.DurationMS)
	}
	return max(position, 0)
}

func (m *model) setTrack(entity soloist.Entity) tea.Cmd {
	changed := entity.URI != m.track.URI
	cover := entity.Cover()
	if changed {
		m.track = spotify.Item{URI: entity.URI}
		if cover == "" || m.coverFailed {
			m.cover, m.coverKey, m.coverFailed = nil, "", false
		}
	}
	if title := entity.Name(); title != "" {
		m.track.Title = title
	}
	if artist := entity.Artist(); artist != "" {
		m.track.Artist = artist
	}
	if album := entity.Album(); album != "" {
		m.track.Album = album
	}
	if cover != "" {
		m.track.Cover = cover
	}
	if duration := entity.Decorations.Playback.DurationMS; duration > 0 {
		m.track.DurationMS = duration
	}
	coverCmd := m.loadCover()
	kind, id, ok := splitSpotifyURI(entity.URI)
	if changed && ok && kind == "track" && (m.track.Artist == "" || m.track.Album == "" || m.track.Cover == "") {
		return tea.Batch(coverCmd, func() tea.Msg {
			item, err := m.api.Track(m.ctx, id)
			return trackResult{uri: entity.URI, item: item, err: err}
		})
	}
	return coverCmd
}

func (m *model) loadCover() tea.Cmd {
	if !m.sixel || m.track.URI == "" || m.track.Cover == "" {
		return nil
	}
	key := m.track.Cover
	if key == m.coverKey {
		return nil
	}
	cover := m.track.Cover
	m.cover, m.coverKey, m.coverFailed = nil, key, false
	return func() tea.Msg {
		image, err := fetchCover(m.ctx, cover)
		return coverResult{key: key, image: image, err: err}
	}
}

var spotifyID = regexp.MustCompile(`^[A-Za-z0-9]{22}$`)

func splitSpotifyURI(uri string) (kind, id string, ok bool) {
	parts := strings.Split(uri, ":")
	if len(parts) != 3 || parts[0] != "spotify" || !spotifyID.MatchString(parts[2]) {
		return "", "", false
	}
	switch parts[1] {
	case "track", "album", "playlist", "episode", "show", "chapter", "audiobook":
		return parts[1], parts[2], true
	}
	return "", "", false
}

func (m *model) openSpotify(uri string) tea.Cmd {
	target := spotifyLink(uri)
	if target == "" {
		return nil
	}
	return func() tea.Msg { return openResult{m.open(target)} }
}

func spotifyLink(uri string) string {
	kind, id, ok := splitSpotifyURI(uri)
	if !ok {
		return ""
	}
	target := url.URL{Scheme: "https", Host: "open.spotify.com", Path: "/" + kind + "/" + id}
	return target.String()
}

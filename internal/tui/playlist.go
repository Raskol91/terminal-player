package tui

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/spotify"
)

type playlistTrack struct {
	playlistID string
	trackURI   string
}

type playlistState struct {
	target      playlistTrack
	checkID     uint64
	cancelCheck context.CancelFunc
	contains    bool
	pageOffset  int
	err         error
	adding      bool
}

type playlistCheckResult struct {
	id       uint64
	contains bool
	offset   int
	err      error
}

type playlistAddResult struct {
	target playlistTrack
	added  bool
	err    error
}

type playlistAuthorizationResult struct{ err error }

func (m *model) playingPlaylistTrack() playlistTrack {
	if m.active {
		contextKind, id, _ := splitSpotifyURI(m.playbackContext.URI)
		trackKind, _, _ := splitSpotifyURI(m.track.URI)
		if contextKind == "playlist" && trackKind == "track" {
			return playlistTrack{playlistID: id, trackURI: m.track.URI}
		}
	}
	return playlistTrack{}
}

func (m *model) syncPlaylist() tea.Cmd {
	var target playlistTrack
	if m.options.SmartShuffle() {
		target = m.playingPlaylistTrack()
	}
	if target == m.playlist.target {
		return nil
	}
	return m.checkPlaylist(target)
}

func (p *playlistState) stopCheck() {
	if p.cancelCheck != nil {
		p.cancelCheck()
		p.cancelCheck = nil
	}
	p.checkID++
}

func (m *model) checkPlaylist(target playlistTrack) tea.Cmd {
	p := &m.playlist
	p.stopCheck()
	p.target, p.contains, p.pageOffset, p.err = target, false, -1, nil
	if target.playlistID == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(m.ctx)
	p.cancelCheck = cancel
	id := p.checkID
	return func() tea.Msg {
		defer cancel()
		offset, contains, err := m.api.PlaylistTrackPage(ctx, target.playlistID, target.trackURI)
		if !contains {
			offset = -1
		}
		return playlistCheckResult{id: id, contains: contains, offset: offset, err: err}
	}
}

func (m *model) addCurrentTrack() tea.Cmd {
	p := &m.playlist
	switch {
	case p.adding || m.authorizing == playlistEditPermission:
		return nil
	case m.authorizing != noEditPermission:
		m.notice = "Finish Spotify access in your browser, then press p"
	case p.target.playlistID == "":
		m.notice = "Play a playlist with Smart Shuffle to use quick add"
	case p.cancelCheck != nil:
		return nil
	case p.err != nil:
		m.notice = p.err.Error()
		return m.checkPlaylist(p.target)
	case p.contains:
		m.notice = "This track is already in the playing playlist"
	default:
		p.adding = true
		target := p.target
		return func() tea.Msg {
			added, err := m.api.AddPlaylistTrack(m.ctx, target.playlistID, target.trackURI)
			return playlistAddResult{target, added, err}
		}
	}
	return nil
}

func (m *model) finishPlaylistAdd(result playlistAddResult) tea.Cmd {
	p := &m.playlist
	p.adding = false
	if errors.Is(result.err, spotify.ErrPlaylistEditAccess) {
		if m.authorizing != noEditPermission {
			m.notice = "Finish Spotify access in your browser, then press p"
			return nil
		}
		m.authorizing = playlistEditPermission
		return func() tea.Msg {
			return playlistAuthorizationResult{m.api.AuthorizePlaylistEdits(m.ctx, m.open)}
		}
	}
	if result.err != nil {
		m.notice = result.err.Error()
		return nil
	}
	if p.target == result.target {
		p.stopCheck()
		p.contains, p.err = true, nil
	}
	m.notice = "Track is already in the playlist"
	if result.added {
		m.notice = "Added to playlist"
	}
	return nil
}

func (m *model) playlistLabel(width int) string {
	p := m.playlist
	var label string
	switch {
	case m.authorizing == playlistEditPermission:
		return "Approve in your browser"
	case p.target.playlistID == "":
		return ""
	case p.cancelCheck != nil:
		return "Checking playlist…"
	case p.err != nil:
		return "Playlist status unknown"
	case p.contains:
		label = "In playlist"
	case p.adding:
		return "Adding to playlist…"
	default:
		label = "Outside playlist   p Add"
	}
	const separator = "  ·  "
	available := width - ansi.StringWidth(label+separator)
	if name := clean(m.playbackContext.Name()); name != "" && available >= 5 {
		link := spotifyLink(m.playbackContext.URI)
		label += separator + "\x1b]8;;" + link + "\x1b\\" + fit(name, available) + "\x1b]8;;\x1b\\"
	}
	return label
}

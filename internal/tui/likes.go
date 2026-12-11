package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"

	"term-player/internal/spotify"
)

type editPermission int

const (
	noEditPermission editPermission = iota
	playlistEditPermission
	libraryEditPermission
)

type likeResult struct {
	track              spotify.Item
	err                error
	afterAuthorization bool
}

func (m *model) likeCurrentTrack() tea.Cmd {
	if m.liking {
		return nil
	}
	if m.authorizing != noEditPermission {
		m.notice = "Finish Spotify access in your browser, then press l"
		return nil
	}
	track := m.track
	if kind, _, _ := splitSpotifyURI(track.URI); kind != "track" {
		m.notice = "Play a song to save it to Liked Songs"
		return nil
	}
	m.liking = true
	return func() tea.Msg {
		return likeResult{track: track, err: m.api.SaveLibraryTrack(m.ctx, track.URI)}
	}
}

func (m *model) finishLike(result likeResult) tea.Cmd {
	if result.afterAuthorization {
		m.authorizing = noEditPermission
	}
	if errors.Is(result.err, spotify.ErrLibraryEditAccess) && !result.afterAuthorization && m.authorizing == noEditPermission {
		m.authorizing = libraryEditPermission
		track := result.track
		return func() tea.Msg {
			err := m.api.AuthorizeLibraryEdits(m.ctx, m.open)
			if err == nil {
				err = m.api.SaveLibraryTrack(m.ctx, track.URI)
			}
			return likeResult{track: track, err: err, afterAuthorization: true}
		}
	}
	m.liking = false
	if result.err != nil {
		m.notice = result.err.Error()
		return nil
	}
	m.notice = "Saved to Liked Songs"
	if result.track.Title != "" {
		m.notice += " · " + result.track.Title
	}
	view := m.library()
	if !m.queueView && view.item.Kind == spotify.LikedSongs && !view.loading {
		return m.load(view.offset)
	}
	return nil
}

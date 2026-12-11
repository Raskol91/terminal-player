package tui

import (
	"context"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"term-player/internal/spotify"
)

type playlistFollow struct {
	target playlistTrack
	id     uint64
	cancel context.CancelFunc
}

type playlistFollowResult struct {
	id   uint64
	page spotify.Page
	ok   bool
}

func (m *model) visiblePlaylist() (*libraryView, playlistTrack) {
	view := m.library()
	if m.queueView || m.help || m.searchEditor != nil || view.search != nil || view.item.Kind != spotify.Playlist {
		return nil, playlistTrack{}
	}
	target := m.playingPlaylistTrack()
	if target.playlistID != view.item.ID {
		return view, playlistTrack{}
	}
	return view, target
}

func (m *model) cancelPlaylistFollow() {
	if m.playlistFollow.cancel != nil {
		m.playlistFollow.cancel()
		m.playlistFollow = playlistFollow{}
	}
}

func (m *model) keepPlaylistCursor() {
	if view, target := m.visiblePlaylist(); target.trackURI != "" {
		m.cancelPlaylistFollow()
		view.followedTrack = target.trackURI
	}
}

func (m *model) followPlayingPlaylist() tea.Cmd {
	view, target := m.visiblePlaylist()
	if m.playlistFollow.target != target {
		m.cancelPlaylistFollow()
	}
	if view == nil {
		return nil
	}
	if target.trackURI == "" {
		view.followedTrack = ""
		return nil
	}
	if view.loading || view.err != nil || view.page.Limited || view.followedTrack == target.trackURI || m.playlistFollow.cancel != nil {
		return nil
	}
	if cursor := playlistTrackCursor(*view, target.trackURI); cursor >= 0 {
		view.cursor, view.followedTrack = cursor, target.trackURI
		return nil
	}
	if view.page.Offset == 0 && view.page.Next < 0 {
		view.followedTrack = target.trackURI
		return nil
	}

	offset := -1
	if m.playlist.target == target {
		if m.playlist.cancelCheck != nil {
			return nil
		}
		if !m.playlist.contains || m.playlist.err != nil {
			view.followedTrack = target.trackURI
			return nil
		}
		offset = m.playlist.pageOffset
	}
	return m.loadPlayingTrackPage(view.item, target, offset)
}

func (m *model) loadPlayingTrackPage(collection spotify.Item, target playlistTrack, offset int) tea.Cmd {
	ctx, cancel := context.WithTimeout(m.ctx, 8*time.Second)
	m.requestID++
	id := m.requestID
	m.playlistFollow = playlistFollow{target: target, id: id, cancel: cancel}
	return func() tea.Msg {
		defer cancel()
		pageOffset := offset
		if pageOffset < 0 {
			located, found, err := m.api.PlaylistTrackPage(ctx, target.playlistID, target.trackURI)
			if err != nil || !found {
				return playlistFollowResult{id: id}
			}
			pageOffset = located
		}
		page, err := m.api.List(ctx, collection, pageOffset)
		return playlistFollowResult{id: id, page: page, ok: err == nil && !page.Limited}
	}
}

func (m *model) finishPlaylistFollow(result playlistFollowResult) {
	if m.playlistFollow.cancel == nil || result.id != m.playlistFollow.id {
		return
	}
	view, target := m.visiblePlaylist()
	current := target == m.playlistFollow.target
	m.cancelPlaylistFollow()
	if view == nil || !current || view.loading {
		return
	}
	view.followedTrack = target.trackURI
	if !result.ok {
		return
	}
	candidate := *view
	candidate.page = result.page
	if cursor := playlistTrackCursor(candidate, target.trackURI); cursor >= 0 {
		view.page, view.offset = result.page, result.page.Offset
		view.cursor, view.top = cursor, 0
	}
}

func playlistTrackCursor(view libraryView, uri string) int {
	return slices.IndexFunc(collectionRows(view), func(entry row) bool {
		return entry.item.Kind == spotify.Track && (entry.item.URI == uri || entry.item.LinkedFromURI == uri)
	})
}

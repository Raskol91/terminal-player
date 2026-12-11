package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"term-player/internal/spotify"
)

type action int

const (
	unavailable action = iota
	openCollection
	playTrack
	playCollection
	loadPage
	openSearch
)

type row struct {
	item   spotify.Item
	title  string
	action action
	offset int
}

func (m *model) library() *libraryView { return &m.views[len(m.views)-1] }

func (m *model) rows() []row {
	if m.queueView {
		rows := make([]row, 0, len(m.queue))
		for _, entry := range m.queue {
			item := spotify.Item{
				Title: entry.Item.Name(), URI: entry.Item.URI, Artist: entry.Item.Artist(),
				DurationMS: entry.Item.Decorations.Playback.DurationMS,
			}
			entry := row{item: item, title: item.Title}
			if kind, _, _ := splitSpotifyURI(item.URI); kind == "track" {
				entry.action = playTrack
			}
			rows = append(rows, entry)
		}
		return rows
	}
	if len(m.views) == 1 {
		return []row{
			{item: spotify.Item{Kind: spotify.LikedSongs, Title: "Liked Songs"}, title: "Liked Songs", action: openCollection},
			{item: spotify.Item{Kind: spotify.Albums, Title: "Saved Albums"}, title: "Saved Albums", action: openCollection},
			{item: spotify.Item{Kind: spotify.Playlists, Title: "Playlists"}, title: "Playlists", action: openCollection},
			{title: "Search Spotify", action: openSearch},
		}
	}
	return collectionRows(*m.library())
}

func collectionRows(view libraryView) []row {
	if view.loading {
		return nil
	}
	var rows []row
	if view.item.Playable && view.search == nil {
		title := "Play album"
		if view.item.Kind == spotify.Playlist {
			title = "Play playlist"
		}
		rows = append(rows, row{item: view.item, title: title, action: playCollection})
	}
	if view.err != nil {
		return append(rows, row{title: "Retry loading", action: loadPage, offset: view.offset})
	}
	if view.page.Limited {
		return rows
	}
	if view.page.Offset > 0 {
		rows = append(rows, row{title: "Previous page", action: loadPage, offset: view.page.Previous})
	}
	for _, item := range view.page.Items {
		entry := row{item: item, title: item.Title}
		switch {
		case item.ID != "" && (item.Kind == spotify.Album || item.Kind == spotify.Playlist):
			entry.action = openCollection
			if view.search != nil && view.search.catalog {
				if item.Kind == spotify.Album {
					entry.title = "Album · " + entry.title
				} else {
					entry.title = "Playlist · " + entry.title
				}
			}
		case item.Kind == spotify.Track && item.Playable:
			entry.action = playTrack
		default:
			entry.title += " · Unavailable"
		}
		rows = append(rows, entry)
	}
	if view.page.Next >= 0 {
		rows = append(rows, row{title: "Next page", action: loadPage, offset: view.page.Next})
	}
	return rows
}

func (m *model) load(offset int) tea.Cmd {
	m.stopLoad()
	m.cancelPlaylistFollow()
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelLoad = cancel
	view := m.library()
	m.requestID++
	view.request, view.offset, view.loading, view.err = m.requestID, offset, true, nil
	request, collection, search := view.request, view.item, view.search
	return func() tea.Msg {
		defer cancel()
		var page spotify.Page
		var err error
		switch {
		case search == nil:
			page, err = m.api.List(ctx, collection, offset)
		case search.catalog:
			page, err = m.api.Search(ctx, search.query, offset)
		default:
			page, err = searchCollection(ctx, m.api, collection, search.query)
		}
		return pageResult{id: request, page: page, err: err}
	}
}

func (m *model) stopLoad() {
	if m.cancelLoad != nil {
		m.cancelLoad()
		m.cancelLoad = nil
	}
}

func (m *model) listTitle() string {
	if m.queueView {
		if len(m.queue) == 0 {
			return "Queue"
		}
		return fmt.Sprintf("Queue · %d upcoming", len(m.queue))
	}
	if search := m.library().search; search != nil {
		if search.catalog {
			return "Search Spotify · " + search.query
		}
		return "Matches · " + search.query
	}
	breadcrumbs := []string{"Library"}
	for _, view := range m.views[1:] {
		breadcrumbs = append(breadcrumbs, view.item.Title)
	}
	return strings.Join(breadcrumbs, " / ")
}

func (m *model) cursor() *int {
	if m.queueView {
		return &m.queueCursor
	}
	return &m.library().cursor
}

func (m *model) top() *int {
	if m.queueView {
		return &m.queueTop
	}
	return &m.library().top
}

func (m *model) selected(rows []row) row {
	index := *m.cursor()
	if index < 0 || index >= len(rows) {
		return row{}
	}
	return rows[index]
}

func (m *model) enter() tea.Cmd {
	if m.queueView {
		return m.playQueued()
	}
	entry := m.selected(m.rows())
	switch entry.action {
	case openSearch:
		m.beginSearch()
	case openCollection:
		m.views = append(m.views, libraryView{item: entry.item})
		return m.load(0)
	case loadPage:
		if entry.offset != m.library().offset {
			m.keepPlaylistCursor()
		}
		return m.load(entry.offset)
	case playTrack, playCollection:
		return m.play(entry)
	}
	return nil
}

func (m *model) play(entry row) tea.Cmd {
	view := m.library()
	start := spotify.Start{}
	var artistSeed spotify.Item
	switch {
	case entry.action == playCollection:
		start.Context = entry.item.URI
	case view.search != nil && view.search.catalog:
		start.URIs = []string{entry.item.URI}
		artistSeed = entry.item
	case view.item.Kind == spotify.LikedSongs:
		for _, item := range view.page.Items {
			if item.Playable && item.Position >= entry.item.Position {
				start.URIs = append(start.URIs, item.URI)
			}
		}
	case view.item.Kind == spotify.Playlist:
		start.Context = view.item.URI
		trackURI := entry.item.URI
		if entry.item.LinkedFromURI != "" {
			trackURI = entry.item.LinkedFromURI
		}
		start.Offset = &spotify.Position{URI: trackURI}
	default:
		start.Context = view.item.URI
		start.Offset = &spotify.Position{Index: &entry.item.Position}
	}
	return m.startPlayback(start, artistSeed)
}

func (m *model) startPlayback(start spotify.Start, artistSeed spotify.Item) tea.Cmd {
	if !m.paired {
		m.notice = "Pair the Windows player in Spotify Devices before starting a track"
		return nil
	}
	if m.starting {
		return nil
	}
	if start.Context == "" && len(start.URIs) == 0 {
		m.notice = "This selection cannot be played"
		return nil
	}
	m.starting = true
	return func() tea.Msg {
		if artistSeed.URI != "" {
			ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
			start.URIs = append(start.URIs, m.api.ArtistFollowups(ctx, artistSeed)...)
			cancel()
		}
		return playResult{err: m.api.Play(m.ctx, m.deviceName, start)}
	}
}

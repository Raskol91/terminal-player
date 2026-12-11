package tui

import (
	tea "charm.land/bubbletea/v2"

	"term-player/internal/soloist"
	"term-player/internal/spotify"
)

type queueAddResult struct {
	title string
	err   error
}

func (m *model) enqueueSelection() tea.Cmd {
	if m.enqueuing {
		m.notice = "Adding the previous song to Queue…"
		return nil
	}
	entry := m.selected(m.rows())
	kind, _, _ := splitSpotifyURI(entry.item.URI)
	if m.queueView || entry.action != playTrack || kind != "track" {
		m.notice = "Highlight a song in Library or Search to add it to Queue"
		return nil
	}
	if !m.paired || !m.active || m.starting {
		m.notice = "Start playback on Terminal Player before adding to Queue"
		return nil
	}
	m.enqueuing = true
	return func() tea.Msg {
		err := m.api.AddToQueue(m.ctx, m.deviceName, entry.item.URI)
		return queueAddResult{title: entry.item.Title, err: err}
	}
}

func (m *model) finishQueueAdd(result queueAddResult) tea.Cmd {
	m.enqueuing = false
	if result.err != nil {
		m.notice = result.err.Error()
		return nil
	}
	m.notice = "Added to Queue · " + result.title
	if m.queueView && m.paired && m.active {
		return m.queryQueue()
	}
	return nil
}

func (m *model) replaceQueue(upcoming []soloist.QueueEntry) {
	cursor := min(m.queueCursor, max(0, len(upcoming)-1))
	if m.queueCursor < len(m.queue) {
		selected := m.queue[m.queueCursor]
		if selected.UID != "" {
			for index, entry := range upcoming {
				if entry.UID == selected.UID && entry.Item.URI == selected.Item.URI {
					cursor = index
					break
				}
			}
		}
	}
	m.queue, m.queueCursor = upcoming, cursor
}

func (m *model) playQueued() tea.Cmd {
	if m.queueCursor >= len(m.queue) {
		return nil
	}
	index := m.queueCursor
	selected := m.queue[index]
	kind, _, _ := splitSpotifyURI(selected.Item.URI)
	if kind != "track" {
		m.notice = "This queue entry is unavailable for direct playback"
		return nil
	}
	if !m.active {
		m.notice = "Select this Windows player in Spotify Devices to play from its queue"
		return nil
	}
	contextKind, _, _ := splitSpotifyURI(m.playbackContext.URI)
	start := spotify.Start{}
	if selected.Source == "context" && !m.options.SmartShuffle() && (contextKind == "album" || contextKind == "playlist") {
		start.Context = m.playbackContext.URI
		start.Offset = &spotify.Position{URI: selected.Item.URI}
	} else {
		for _, entry := range m.queue[index:] {
			if entryKind, _, _ := splitSpotifyURI(entry.Item.URI); entryKind == "track" {
				start.URIs = append(start.URIs, entry.Item.URI)
			}
		}
	}
	return m.startPlayback(start, spotify.Item{})
}

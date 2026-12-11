package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"term-player/internal/soloist"
)

func (m *model) key(key string) tea.Cmd {
	switch key {
	case "ctrl+c", "q":
		return tea.Quit
	case "?":
		m.help, m.helpScroll = !m.help, 0
		return nil
	}
	if m.help {
		switch key {
		case "esc":
			m.help = false
		case "up":
			m.helpScroll = max(0, m.helpScroll-1)
		case "down":
			m.helpScroll = min(len(helpLines)-1, m.helpScroll+1)
		}
		return nil
	}
	m.notice = ""
	switch key {
	case "up":
		m.keepPlaylistCursor()
		cursor := m.cursor()
		*cursor = max(0, *cursor-1)
	case "down":
		m.keepPlaylistCursor()
		cursor := m.cursor()
		*cursor = min(max(0, len(m.rows())-1), *cursor+1)
	case "home":
		if m.queueView {
			m.queueCursor = 0
		}
	case "end":
		if m.queueView {
			m.queueCursor = max(0, len(m.queue)-1)
		}
	case "enter":
		return m.enter()
	case "/":
		m.beginSearch()
	case "esc":
		if m.queueView {
			m.queueView = false
		} else if len(m.views) > 1 {
			m.stopLoad()
			m.views = m.views[:len(m.views)-1]
		}
	case "tab":
		m.queueView = !m.queueView
		if m.queueView && m.paired {
			return m.queryQueue()
		}
	case "a":
		if m.sixel {
			m.expanded = !m.expanded
		} else {
			m.notice = "Inline cover art needs Sixel support in Windows Terminal 1.22 or newer"
		}
	case "o":
		return m.openSpotify(m.track.URI)
	case "p":
		return m.addCurrentTrack()
	case "l":
		return m.likeCurrentTrack()
	case "e":
		return m.enqueueSelection()
	case "space", " ":
		command := "play"
		if m.status == "playing" || m.status == "buffering" {
			command = "pause"
		}
		return m.send(soloist.Command{Name: command})
	case "left":
		return m.send(soloist.Command{Name: "skip_prev"})
	case "right":
		return m.send(soloist.Command{Name: "skip_next"})
	case "shift+left":
		return m.seek(-5000)
	case "shift+right":
		return m.seek(5000)
	case "s", "S", "shift+s":
		enabled := !m.options.Shuffle
		return m.send(soloist.Command{Name: "set_shuffle", Enabled: &enabled})
	case "-":
		return m.setVolume(-5)
	case "+", "=":
		return m.setVolume(5)
	case "r":
		return m.cycleRepeat()
	}
	return nil
}

func (m *model) seek(delta int) tea.Cmd {
	position := max(0, m.positionAt(time.Now())+delta)
	if m.track.DurationMS > 0 {
		position = min(position, m.track.DurationMS)
	}
	return m.send(soloist.Command{Name: "seek", PositionMS: &position})
}

func (m *model) setVolume(delta int) tea.Cmd {
	volume := max(0, min(100, m.volume+delta))
	return m.send(soloist.Command{Name: "set_volume", Volume: &volume})
}

func (m *model) cycleRepeat() tea.Cmd {
	on, off := true, false
	switch m.options.Repeat {
	case "context":
		return m.send(soloist.Command{Name: "set_repeat_context", Enabled: &off}, soloist.Command{Name: "set_repeat_track", Enabled: &on})
	case "track":
		return m.send(soloist.Command{Name: "set_repeat_track", Enabled: &off}, soloist.Command{Name: "set_repeat_context", Enabled: &off})
	default:
		return m.send(soloist.Command{Name: "set_repeat_track", Enabled: &off}, soloist.Command{Name: "set_repeat_context", Enabled: &on})
	}
}

func (m *model) send(commands ...soloist.Command) tea.Cmd {
	if !m.paired || !m.active {
		m.notice = "Choose a track on this Windows player first"
		return nil
	}
	if m.transportBusy {
		return nil
	}
	m.transportBusy = true
	return func() tea.Msg {
		return commandResult{err: m.speaker.Send(m.ctx, commands...), playback: true}
	}
}

func (m *model) queryQueue() tea.Cmd {
	return func() tea.Msg {
		return commandResult{err: m.speaker.Send(m.ctx, soloist.Command{Name: "get_queue"})}
	}
}

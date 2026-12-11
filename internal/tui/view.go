package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/spotify"
)

var bold = lipgloss.NewStyle().Bold(true)
var emphasis = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))

var helpLines = []string{
	"↑ / ↓         Move in the list",
	"Enter         Open or play the selected item",
	"Esc           Back",
	"Tab           Switch Library and Queue",
	"Home / End    First or last song in Queue",
	"/             Search Spotify or the open playlist",
	"Space         Play or pause",
	"← / →         Previous or next track",
	"Shift+← / →   Seek 5 seconds",
	"s             Toggle shuffle",
	"l             Save the current song to Liked Songs",
	"e             Add the highlighted song to Queue",
	"p             Add current track to the playing playlist",
	"- / +         Adjust volume",
	"r             Cycle repeat",
	"a             Expand or collapse the cover",
	"o             Open the current track in Spotify",
	"q             Quit",
}

func (m *model) frame(now time.Time) frame {
	width := max(1, m.width-1)
	if m.width < 28 || m.height < 12 {
		return frame{lines: []string{fit("Resize to 28 × 12 to use Terminal Player", width)}}
	}
	margin := 2
	if width < 40 {
		margin = 1
	}
	inset := strings.Repeat(" ", margin)
	contentWidth := width - margin
	view := frame{}
	if m.height >= 18 {
		view.lines = append(view.lines, "")
	}
	header := m.nowPlaying(now, contentWidth, margin, &view)
	view.lines = append(view.lines, header...)
	if m.searchEditor != nil {
		label := "Search playlist"
		switch {
		case m.searchEditor.catalog:
			label = "Search Spotify"
		case m.library().item.Kind == spotify.Playlists:
			label = "Search your playlists"
		}
		view.lines = append(view.lines, "", inset+bold.Render(label), inset+m.searchEditor.line(contentWidth))
		for _, hint := range wrap(contentWidth, []string{"Enter Search", "Esc Back"}) {
			view.lines = append(view.lines, inset+hint)
		}
		return view
	}
	if m.help {
		view.lines = append(view.lines, "", inset+bold.Render("Keys"))
		height := max(1, m.height-len(view.lines)-1)
		m.helpScroll = min(m.helpScroll, max(0, len(helpLines)-height))
		for _, line := range helpLines[m.helpScroll:min(len(helpLines), m.helpScroll+height)] {
			view.lines = append(view.lines, inset+fit(line, contentWidth))
		}
		view.lines = append(view.lines, inset+fit("↑↓ Scroll   Esc Close", contentWidth))
		return view
	}

	rows := m.rows()
	footer := m.hints(contentWidth, rows)
	banner := m.banner()
	if banner != "" {
		notice := wrap(contentWidth, strings.Fields(clean(banner)))
		room := max(0, m.height-len(view.lines)-len(footer)-3)
		for _, line := range notice[:min(2, len(notice), room)] {
			view.lines = append(view.lines, inset+line)
		}
	}
	if m.height >= 18 {
		view.lines = append(view.lines, "")
	}
	view.lines = append(view.lines, inset+bold.Render(fit(clean(m.listTitle()), contentWidth)))

	listHeight := max(1, m.height-len(view.lines)-len(footer)-1)
	if len(rows) == 0 {
		message := "Nothing here yet"
		if m.queueView {
			message = "Nothing queued"
		} else if m.library().loading {
			message = "Loading…"
			if m.library().search != nil {
				message = "Searching…"
			}
		} else if m.library().page.Limited {
			message = "Track list unavailable"
		} else if m.library().search != nil {
			message = "No matches"
		}
		view.lines = append(view.lines, inset+message)
	} else {
		start := m.visibleStart(len(rows), listHeight)
		for index := start; index < min(start+listHeight, len(rows)); index++ {
			view.lines = append(view.lines, inset+renderRow(rows[index], index == *m.cursor(), contentWidth))
		}
	}
	if m.height >= 18 && len(view.lines)+len(footer) < m.height {
		view.lines = append(view.lines, "")
	}
	for _, hint := range footer {
		view.lines = append(view.lines, inset+hint)
	}
	return view
}

func (m *model) nowPlaying(now time.Time, width, margin int, view *frame) []string {
	inset := strings.Repeat(" ", margin)
	coverColumns, coverRows := 0, 0
	if m.sixel && m.track.URI != "" {
		side := 34
		if m.expanded {
			side = 92
		}
		side = min(side, max(10, width/3*m.cellW), max(10, (m.height-10)*m.cellH))
		coverColumns, coverRows = (side+m.cellW-1)/m.cellW+2, (side+m.cellH-1)/m.cellH
		if m.cover != nil {
			view.images = append(view.images, graphic{
				key: m.coverKey, image: m.cover,
				row: len(view.lines), col: margin, width: side, height: side,
				rows: coverRows, cols: coverColumns - 2,
			})
		}
	}
	playingWidth := max(1, width-coverColumns)
	start := inset + strings.Repeat(" ", coverColumns)
	logo := whiteWordmark
	logoKey := "spotify-white"
	if m.light {
		logo, logoKey = blackWordmark, "spotify-black"
	}
	logoColumns, logoRows := 0, 0
	if m.sixel && logo != nil && playingWidth >= 28 {
		const logoWidth = 79
		logoHeight := (logoWidth*logo.Bounds().Dy() + logo.Bounds().Dx() - 1) / logo.Bounds().Dx()
		logoColumns, logoRows = (logoWidth+m.cellW-1)/m.cellW, (logoHeight+m.cellH-1)/m.cellH
		view.images = append(view.images, graphic{
			key: logoKey, image: logo, row: len(view.lines), col: margin + width - logoColumns,
			width: logoWidth, height: logoHeight, rows: logoRows, cols: logoColumns,
		})
	}
	lineWidth := func(row int) int {
		if row < logoRows {
			return max(1, playingWidth-logoColumns-2)
		}
		return playingWidth
	}
	title := m.track.Title
	if title == "" {
		title = "Choose a track"
		if m.track.URI != "" {
			title = "Now Playing"
		}
	}
	lines := []string{start + bold.Render(fit(clean(title), lineWidth(0)))}
	if logoRows == 0 {
		tag := "Spotify"
		space := playingWidth - ansi.StringWidth(lines[0]) + ansi.StringWidth(start) - len(tag)
		if space >= 2 {
			lines[0] += strings.Repeat(" ", space) + tag
		}
	}
	if details := trackDetails(m.track.Artist, m.track.Album); details != "" {
		lines = append(lines, start+fit(details, lineWidth(len(lines))))
	}
	if m.track.URI != "" {
		lines = append(lines, start+m.progress(now, lineWidth(len(lines))))
	}
	for len(lines) < max(coverRows, logoRows) {
		lines = append(lines, "")
	}
	if label := m.playlistLabel(width); label != "" {
		lines = append(lines, inset+fit(label, width))
	}
	play := "Space Play"
	if m.status == "playing" || m.status == "buffering" {
		play = "Space Pause"
	}
	shuffle := "Off"
	if m.options.SmartShuffle() {
		shuffle = "Smart"
	} else if m.options.Shuffle {
		shuffle = "On"
	}
	controlHints := []string{"← Previous", play, "→ Next", "s Shuffle [" + shuffle + "]"}
	for _, line := range wrap(width, controlHints) {
		lines = append(lines, inset+line)
	}
	return lines
}

func (m *model) progress(now time.Time, width int) string {
	status := "Stopped"
	switch m.status {
	case "playing":
		status = "Playing"
	case "paused":
		status = "Paused"
	case "buffering":
		status = "Buffering"
	}
	position := m.positionAt(now)
	timing := clock(position) + " / " + clock(m.track.DurationMS)
	tail := fmt.Sprintf("  %s · %d%%", status, m.volume)
	if m.options.Repeat == "context" || m.options.Repeat == "track" {
		tail += " · Repeat " + m.options.Repeat
	}
	if width < 34 {
		return fit(timing+"  "+status, width)
	}
	bars := min(20, max(4, width-ansi.StringWidth(clock(position)+clock(m.track.DurationMS)+tail)-4))
	filled := 0
	if m.track.DurationMS > 0 {
		filled = min(bars, bars*position/m.track.DurationMS)
	}
	meter := emphasis.Render(strings.Repeat("━", filled)) + strings.Repeat("─", bars-filled)
	return fit(clock(position)+"  "+meter+"  "+clock(m.track.DurationMS)+tail, width)
}

func (m *model) banner() string {
	switch {
	case m.connection != "":
		return m.connection
	case m.authorizing == libraryEditPermission:
		return "Approve Liked Songs access in your browser"
	case m.notice != "":
		return m.notice
	case m.starting:
		return "Starting playback…"
	case !m.queueView && m.library().err != nil:
		return m.library().err.Error()
	case !m.queueView && m.library().page.Limited:
		return "Spotify limits track browsing for this playlist"
	case m.coverFailed:
		return "Cover unavailable"
	default:
		return ""
	}
}

func (m *model) hints(width int, rows []row) []string {
	hints := []string{"↑↓ Move"}
	entry := m.selected(rows)
	switch entry.action {
	case openSearch:
		hints = append(hints, "Enter Search")
	case openCollection:
		hints = append(hints, "Enter Open")
	case playTrack, playCollection:
		hints = append(hints, "Enter Play")
		if !m.queueView && entry.action == playTrack {
			hints = append(hints, "e Queue")
		}
	case loadPage:
		hints = append(hints, "Enter Select")
	}
	if kind, _, _ := splitSpotifyURI(m.track.URI); kind == "track" {
		hints = append(hints, "l Like")
	}
	if m.canSearch() && entry.action != openSearch {
		hints = append(hints, "/ Search")
	}
	if m.queueView || len(m.views) > 1 {
		hints = append(hints, "Esc Back")
	}
	if m.queueView {
		hints = append(hints, "Tab Library")
	} else {
		hints = append(hints, "Tab Queue")
	}
	return wrap(width, append(hints, "? Keys"))
}

func (m *model) visibleStart(count, height int) int {
	top, cursor := m.top(), m.cursor()
	*cursor = max(0, min(*cursor, count-1))
	*top = max(0, min(*top, count-height))
	*top = max(*cursor-height+1, min(*top, *cursor))
	return *top
}

func renderRow(row row, selected bool, width int) string {
	prefix := "  "
	if selected {
		prefix = "› "
	}
	title := clean(row.title)
	if title == "" {
		title = "Unknown track"
	}
	detail := clean(row.item.Artist)
	if detail != "" && width >= 52 {
		title += "  ·  " + detail
	}
	var timecode string
	if row.item.DurationMS > 0 && width >= 22 {
		timecode = clock(row.item.DurationMS)
	}
	if timecode != "" {
		space := width - len(timecode) - 2
		title = fit(title, space-2)
		title += strings.Repeat(" ", space-ansi.StringWidth(title)) + timecode
	} else {
		title = fit(title, width-2)
	}
	if selected {
		title = bold.Render(title)
	}
	if link := spotifyLink(row.item.URI); link != "" {
		title = "\x1b]8;;" + link + "\x1b\\" + title + "\x1b]8;;\x1b\\"
	}
	return prefix + title
}

func trackDetails(artist, album string) string {
	switch {
	case artist == "":
		return clean(album)
	case album == "":
		return clean(artist)
	default:
		return clean(artist + " · " + album)
	}
}

func clock(ms int) string {
	seconds := max(0, ms/1000)
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

func wrap(width int, items []string) []string {
	var lines []string
	var line string
	for _, item := range items {
		item = fit(item, width)
		if line == "" {
			line = item
		} else if ansi.StringWidth(line)+2+ansi.StringWidth(item) <= width {
			line += "  " + item
		} else {
			lines = append(lines, line)
			line = item
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

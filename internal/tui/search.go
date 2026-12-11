package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"term-player/internal/spotify"
)

type librarySearch struct {
	catalog bool
	query   string
}

type searchEditor struct {
	catalog bool
	text    []rune
	cursor  int
}

func (m *model) canSearch() bool {
	if m.queueView {
		return false
	}
	view := m.library()
	if view.loading && view.search == nil {
		return false
	}
	return len(m.views) == 1 || view.search != nil ||
		view.item.Kind == spotify.Playlists || view.item.Kind == spotify.Playlist
}

func (m *model) beginSearch() {
	if !m.canSearch() {
		return
	}
	view := m.library()
	if view.page.Limited {
		m.notice = "Spotify limits track browsing for this playlist"
		return
	}
	editor := &searchEditor{catalog: len(m.views) == 1}
	if view.search != nil {
		editor.catalog = view.search.catalog
		editor.text = []rune(view.search.query)
		editor.cursor = len(editor.text)
	}
	m.searchEditor = editor
}

func (m *model) editSearch(msg tea.KeyPressMsg) tea.Cmd {
	editor := m.searchEditor
	switch msg.String() {
	case "ctrl+c":
		return tea.Quit
	case "esc":
		m.searchEditor = nil
	case "enter":
		return m.submitSearch()
	case "backspace":
		if editor.cursor > 0 {
			editor.text = slices.Delete(editor.text, editor.cursor-1, editor.cursor)
			editor.cursor--
		}
	case "delete":
		if editor.cursor < len(editor.text) {
			editor.text = slices.Delete(editor.text, editor.cursor, editor.cursor+1)
		}
	case "left":
		editor.cursor = max(0, editor.cursor-1)
	case "right":
		editor.cursor = min(len(editor.text), editor.cursor+1)
	case "home":
		editor.cursor = 0
	case "end":
		editor.cursor = len(editor.text)
	case "space", " ":
		editor.insert(" ")
	default:
		if text := clean(msg.Key().Text); text != "" {
			editor.insert(text)
		}
	}
	return nil
}

func (m *model) submitSearch() tea.Cmd {
	editor := m.searchEditor
	query := strings.TrimSpace(string(editor.text))
	if query == "" {
		return nil
	}
	scope := m.library().item
	if editor.catalog {
		scope = spotify.Item{Title: "Search Spotify"}
	}
	view := libraryView{item: scope, search: &librarySearch{catalog: editor.catalog, query: query}}
	if m.library().search == nil {
		m.views = append(m.views, view)
	} else {
		*m.library() = view
	}
	m.searchEditor = nil
	return m.load(0)
}

func (e *searchEditor) insert(text string) {
	runes := []rune(text)
	e.text = slices.Insert(e.text, e.cursor, runes...)
	e.cursor += len(runes)
}

func (e *searchEditor) line(width int) string {
	left := string(e.text[:e.cursor])
	right := string(e.text[e.cursor:])
	if extra := ansi.StringWidth(left) - (width - 3); extra > 0 {
		left = ansi.TruncateLeft(left, extra, "")
	}
	return fit("› "+left+"▏"+right, width)
}

func searchCollection(ctx context.Context, api libraryAPI, collection spotify.Item, query string) (spotify.Page, error) {
	words := strings.Fields(strings.ToLower(query))
	matches := spotify.Page{Next: -1}
	for offset := 0; ; {
		if err := ctx.Err(); err != nil {
			return spotify.Page{}, err
		}
		page, err := api.List(ctx, collection, offset)
		if err != nil || page.Limited {
			return page, err
		}
		for _, item := range page.Items {
			haystack := strings.ToLower(item.Title + " " + item.Artist + " " + item.Album)
			if matchesWords(haystack, words) {
				matches.Items = append(matches.Items, item)
			}
		}
		if page.Next <= offset {
			return matches, nil
		}
		offset = page.Next
	}
}

func matchesWords(haystack string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(haystack, word) {
			return false
		}
	}
	return true
}

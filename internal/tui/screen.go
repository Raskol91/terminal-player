package tui

import (
	"fmt"
	"image"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type graphic struct {
	key                     string
	image                   image.Image
	row, col, width, height int
	rows, cols              int
}

type frame struct {
	lines  []string
	images []graphic
}

type screen struct {
	output        io.Writer
	width, height int
	lines         []string
	images        []graphic
	encoded       []string
	err           error
}

func (s *screen) start() error {
	_, err := io.WriteString(s.output, "\x1b[?1049h\x1b[?25l\x1b[?2004h")
	return err
}

func (s *screen) restore() {
	io.WriteString(s.output, "\x1b[0m\x1b[?2004l\x1b[?25h\x1b[?1049l")
}

func (s *screen) draw(view frame, width, height int) error {
	var buf strings.Builder
	sameGraphics := slices.EqualFunc(s.images, view.images, func(a, b graphic) bool {
		return a.key == b.key && a.row == b.row && a.col == b.col &&
			a.width == b.width && a.height == b.height && a.rows == b.rows && a.cols == b.cols
	})
	if !sameGraphics {
		s.encoded = make([]string, len(view.images))
		for index, g := range view.images {
			s.encoded[index] = encodeSixel(g.image, g.width, g.height)
		}
	}
	repaint := !sameGraphics || s.width != width || s.height != height
	if repaint {
		buf.WriteString("\x1b[2J")
		s.lines = nil
		s.width, s.height = width, height
	}
	lines := view.lines[:min(len(view.lines), height)]
	for row := 0; row < min(height, max(len(s.lines), len(lines))); row++ {
		old, next := lineAt(s.lines, row), lineAt(lines, row)
		if old == next {
			continue
		}
		if repaint {
			fmt.Fprintf(&buf, "\x1b[%d;1H%s", row+1, fit(next, width-1))
			continue
		}
		// Images are laid out from left to right. Keep timer and metadata
		// updates outside their cells so the terminal keeps the existing pixels.
		col := 0
		for _, g := range view.images {
			if row >= g.row && row < g.row+g.rows {
				writeTextSpan(&buf, row, col, min(g.col, width-1), old, next)
				col = max(col, g.col+g.cols)
			}
		}
		if col == 0 {
			fmt.Fprintf(&buf, "\x1b[%d;1H\x1b[2K%s", row+1, fit(next, width-1))
		} else {
			writeTextSpan(&buf, row, col, width-1, old, next)
		}
	}
	if repaint {
		for i, g := range view.images {
			if g.row+g.rows <= height && s.encoded[i] != "" {
				fmt.Fprintf(&buf, "\x1b[%d;%dH%s", g.row+1, g.col+1, s.encoded[i])
			}
		}
	}
	s.lines, s.images = lines, view.images
	if buf.Len() == 0 {
		return nil
	}
	_, err := io.WriteString(s.output, buf.String())
	return err
}

func writeTextSpan(buf *strings.Builder, row, left, right int, old, next string) {
	if left >= right {
		return
	}
	old = ansi.Cut(old, left, right)
	next = ansi.Cut(next, left, right)
	if old == next {
		return
	}
	padding := max(0, ansi.StringWidth(old)-ansi.StringWidth(next))
	fmt.Fprintf(buf, "\x1b[%d;%dH%s%s", row+1, left+1, next, strings.Repeat(" ", padding))
}

func lineAt(lines []string, index int) string {
	if index < len(lines) {
		return lines[index]
	}
	return ""
}

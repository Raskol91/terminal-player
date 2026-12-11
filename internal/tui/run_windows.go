package tui

import (
	"context"
	"errors"
	"os"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/windows"
	"golang.org/x/term"
)

func Run(ctx context.Context, api libraryAPI, speaker speakerAPI, device string, open func(string) error) error {
	output := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(output, &mode); err != nil {
		return err
	}
	if err := windows.SetConsoleMode(output, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
		return err
	}
	defer windows.SetConsoleMode(output, mode)

	terminal := &screen{output: os.Stdout}
	defer terminal.restore()
	if err := terminal.start(); err != nil {
		return err
	}
	m := newModel(ctx, api, speaker, device, open)
	m.screen = terminal
	m.measure = func() (int, int) {
		width, height, _ := term.GetSize(int(os.Stdout.Fd()))
		return width, height
	}
	program := tea.NewProgram(m, tea.WithContext(ctx), tea.WithoutRenderer())
	_, err := program.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(err, terminal.err)
}

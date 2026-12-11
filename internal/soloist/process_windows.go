package soloist

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const Downloads = "https://developer.spotify.com/personal/documentation/soloist/reference/downloads-and-updates"

type Config struct {
	Executable string
	DeviceName string
	Key        string
	Directory  string
}

// Run owns the helper process and the loopback connection for this player session.
func (c *Client) Run(ctx context.Context, settings Config) {
	defer close(c.events)
	if ctx.Err() != nil {
		return
	}
	err := c.run(ctx, settings)
	if err != nil && ctx.Err() == nil {
		c.emit(ctx, Event{Type: "helper_error", Message: err.Error()})
	}
}

func (c *Client) run(ctx context.Context, settings Config) error {
	if settings.Key == "" {
		return errors.New("Soloist needs your API key. Run term-player.exe setup")
	}
	if info, err := os.Stat(settings.Executable); err != nil || info.IsDir() {
		return errors.New("Soloist is missing. Run term-player.exe setup to select soloist.exe")
	}
	data := filepath.Join(settings.Directory, "data")
	cache := filepath.Join(settings.Directory, "cache")
	for _, dir := range []string{data, cache} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create Soloist storage: %w", err)
		}
	}

	cmd := exec.CommandContext(ctx, settings.Executable, "--device-name", settings.DeviceName,
		"--api-key", settings.Key, "--data-dir", data, "--cache-dir", cache, "--cache-size", "128",
		"--initial-volume", "70", "--ws", "127.0.0.1:0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	log := &pairingLog{notify: func() {
		c.emit(ctx, Event{Type: "pairing_rejected", Message: "Spotify rejected Soloist pairing. Check the key with term-player.exe soloist-key, or try pairing from Spotify on your phone."})
	}}
	cmd.Stdout, cmd.Stderr = log, log
	launchedAt := time.Now()
	if err := cmd.Start(); err != nil {
		return errors.New("Could not start Soloist. Select the official Windows x64 soloist.exe in setup")
	}
	done := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		close(done)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-done
	}()

	endpoint, err := waitForEndpoint(ctx, cmd.Process.Pid, data, launchedAt, done)
	if err != nil {
		select {
		case <-done:
			return explainExit(exitErr)
		default:
			return err
		}
	}

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-sessionCtx.Done():
		case <-done:
			cancel()
		}
	}()
	for sessionCtx.Err() == nil {
		_ = c.listen(sessionCtx, endpoint)
		if sessionCtx.Err() != nil {
			break
		}
		c.emit(sessionCtx, Event{Type: "disconnected", Message: "Soloist disconnected. Reconnecting…"})
		select {
		case <-sessionCtx.Done():
		case <-time.After(time.Second):
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	<-done
	return explainExit(exitErr)
}

func waitForEndpoint(ctx context.Context, pid int, data string, launchedAt time.Time, done <-chan struct{}) (string, error) {
	timeout := time.NewTimer(12 * time.Second)
	defer timeout.Stop()
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	for {
		recordedPID := readNumber(filepath.Join(data, "soloist.pid"))
		portFile := filepath.Join(data, "ws.port")
		if info, err := os.Stat(portFile); err == nil && recordedPID == pid && !info.ModTime().Before(launchedAt) {
			if port := readNumber(portFile); port > 0 && port <= 65535 {
				return fmt.Sprintf("ws://127.0.0.1:%d/", port), nil
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-done:
			return "", errors.New("Soloist stopped before its controls were ready")
		case <-timeout.C:
			return "", errors.New("Soloist controls did not start. Check your Soloist key and close any other Terminal Player window")
		case <-poll.C:
		}
	}
}

func readNumber(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	value, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return value
}

func explainExit(err error) error {
	var exited *exec.ExitError
	if errors.As(err, &exited) {
		if exited.ExitCode() == 10 {
			return errors.New("Soloist expired. Replace soloist.exe with the current Spotify build, then restart Terminal Player")
		}
		return fmt.Errorf("Soloist stopped (%d). Check your API key and Soloist path with term-player.exe setup", exited.ExitCode())
	}
	return errors.New("Soloist stopped. Restart Terminal Player to reconnect")
}

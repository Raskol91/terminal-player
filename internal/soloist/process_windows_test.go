package soloist

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsHelperRecoveryMessages(t *testing.T) {
	root := t.TempDir()
	client := NewClient()
	client.Run(t.Context(), Config{Executable: filepath.Join(root, "missing.exe"), Key: "fixture"})
	event := <-client.Events()
	if event.Type != "helper_error" || !strings.Contains(event.Message, "term-player.exe setup") {
		t.Fatalf("missing helper did not offer setup: %+v", event)
	}

	expired := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "exit 10").Run()
	if message := explainExit(expired).Error(); !strings.Contains(message, "expired") || !strings.Contains(message, "Replace soloist.exe") {
		t.Fatalf("expired helper did not offer an update: %s", message)
	}
}

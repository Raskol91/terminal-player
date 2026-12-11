package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/danieljoos/wincred"
	"golang.org/x/sys/windows"

	"term-player/internal/spotify"
)

const soloistKeyTarget = "TermPlayer/Soloist"

type settings struct {
	SoloistPath  string `json:"soloist_path"`
	ClientID     string `json:"client_id"`
	DeviceName   string `json:"device_name"`
	TermsVersion int    `json:"terms_version,omitempty"`
}

func lockSettings(directory string) (func(), error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	path, err := windows.UTF16PtrFromString(filepath.Join(directory, "session.lock"))
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, errors.New("Terminal Player is already running. Close the other window and try again")
	}
	if err != nil {
		return nil, fmt.Errorf("lock Terminal Player settings: %w", err)
	}
	return func() { _ = windows.CloseHandle(handle) }, nil
}

func loadSettings(directory string) (settings, error) {
	var value settings
	content, err := os.ReadFile(filepath.Join(directory, "settings.json"))
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(content, &value); err != nil {
		return settings{}, errors.New("Terminal Player settings could not be read. Run term-player.exe setup")
	}
	if !validClientID(value.ClientID) || value.DeviceName == "" {
		return value, errors.New("Terminal Player needs configuration. Run term-player.exe setup")
	}
	return value, nil
}

func saveSettings(directory string, value settings) error {
	content, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(directory, "settings-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(directory, "settings.json"))
}

func (s settings) tokenTarget() string { return "TermPlayer/Spotify/" + s.ClientID }

func (s settings) loadToken() (spotify.Token, error) {
	var token spotify.Token
	content, err := loadSecret(s.tokenTarget())
	if err != nil || len(content) == 0 {
		return token, err
	}
	if err := json.Unmarshal(content, &token); err != nil {
		return spotify.Token{}, spotify.ErrSignIn
	}
	return token, nil
}

func (s settings) saveToken(token spotify.Token) error {
	content, err := json.Marshal(token)
	if err != nil {
		return err
	}
	return saveSecret(s.tokenTarget(), content)
}

func loadSecret(target string) ([]byte, error) {
	credential, err := wincred.GetGenericCredential(target)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read Windows Credential Manager: %w", err)
	}
	return credential.CredentialBlob, nil
}

func saveSecret(target string, content []byte) error {
	credential := wincred.NewGenericCredential(target)
	credential.Persist = wincred.PersistLocalMachine
	credential.CredentialBlob = content
	if err := credential.Write(); err != nil {
		return fmt.Errorf("write Windows Credential Manager: %w", err)
	}
	return nil
}

func newDeviceName() string {
	random := make([]byte, 4)
	rand.Read(random)
	return "Terminal Player " + hex.EncodeToString(random)
}

func validClientID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil
}

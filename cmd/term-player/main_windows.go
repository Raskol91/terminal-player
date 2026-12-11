package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/term"

	"term-player"
	"term-player/internal/soloist"
	"term-player/internal/spotify"
	"term-player/internal/tui"
)

const version = "0.1.10"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) > 1 {
		return errors.New("Run term-player.exe --help for usage")
	}
	command := ""
	if len(args) == 1 {
		command = args[0]
	}
	switch command {
	case "help", "--help", "-h":
		fmt.Print("Terminal Player\n\n  term-player.exe              Open the player\n  term-player.exe setup        Configure Spotify and Soloist\n  term-player.exe login        Renew Spotify library access\n  term-player.exe soloist-key  Replace the Soloist key and reopen the player\n  term-player.exe terms        Read the terms of use\n  term-player.exe --version\n")
		return nil
	case "terms":
		fmt.Print(terminalplayer.Terms)
		return nil
	case "--version":
		fmt.Println("Terminal Player", version)
		return nil
	case "", "setup", "login", "soloist-key":
	default:
		return errors.New("Unknown command. Run term-player.exe --help for usage")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return errors.New("Open Windows Terminal and run term-player.exe there")
	}

	local, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	directory := filepath.Join(local, "TermPlayer")
	unlock, err := lockSettings(directory)
	if err != nil {
		return err
	}
	defer unlock()
	config, err := loadSettings(directory)
	setupNeeded := command == "setup" || errors.Is(err, os.ErrNotExist)
	if err != nil && !setupNeeded {
		return err
	}
	input := bufio.NewReader(os.Stdin)
	if config.TermsVersion != terminalplayer.TermsVersion {
		if err := acceptTerms(input, os.Stdout); err != nil {
			return err
		}
		config.TermsVersion = terminalplayer.TermsVersion
		if !setupNeeded {
			if err := saveSettings(directory, config); err != nil {
				return err
			}
		}
	}
	if setupNeeded {
		config, err = setup(directory, config, input)
		if err != nil {
			return err
		}
	} else if command == "login" {
		_, err := signIn(ctx, config)
		return err
	} else if command == "soloist-key" {
		if err := configureSoloistKey(); err != nil {
			return err
		}
	}

	token, err := loadStartupToken(config.loadToken, func() (spotify.Token, error) {
		return signIn(ctx, config)
	})
	if err != nil {
		return err
	}
	key, err := loadSecret(soloistKeyTarget)
	if err != nil {
		return err
	}

	playerCtx, stop := context.WithCancel(ctx)
	speaker := soloist.NewClient()
	speakerDone := make(chan struct{})
	go func() {
		defer close(speakerDone)
		speaker.Run(playerCtx, soloist.Config{
			Executable: config.SoloistPath, DeviceName: config.DeviceName,
			Key: string(key), Directory: filepath.Join(directory, "soloist"),
		})
	}()
	defer func() {
		stop()
		<-speakerDone
	}()

	api := spotify.NewClient(spotify.NewAuth(config.ClientID, token, config.saveToken))
	return tui.Run(playerCtx, api, speaker, config.DeviceName, openBrowser)
}

func acceptTerms(input *bufio.Reader, output io.Writer) error {
	fmt.Fprintln(output, terminalplayer.Terms)
	fmt.Fprint(output, "Accept the terms of use? [y/N]: ")
	reply, err := input.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read terms response: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(reply)) {
	case "y", "yes":
		return nil
	default:
		return errors.New("The Spotify integration requires accepting the terms. Run term-player.exe terms to review them")
	}
}

func setup(directory string, config settings, reader *bufio.Reader) (settings, error) {
	fmt.Println("Terminal Player setup")
	fmt.Println()
	fmt.Println("Use the same Spotify Premium account for these steps and for pairing.")
	fmt.Println("1. Download the Windows x64 Soloist ZIP, extract it, and note the path to soloist.exe.")
	fmt.Println("   " + soloist.Downloads)
	fmt.Println("2. Generate a personal Soloist API key.")
	fmt.Println("   https://developer.spotify.com/dashboard/soloist")
	fmt.Println("3. In the Spotify Developer Dashboard, create an app with Web API access.")
	fmt.Println("   https://developer.spotify.com/dashboard")
	fmt.Println("   Register this Redirect URI exactly, then copy the app's Client ID.")
	fmt.Println("   " + spotify.RedirectURI)
	fmt.Println()

	path, err := prompt(reader, "Path to soloist.exe", config.SoloistPath)
	if err != nil {
		return config, err
	}
	path, err = filepath.Abs(strings.Trim(path, "\"'"))
	if err != nil {
		return config, err
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() || !strings.EqualFold(filepath.Ext(path), ".exe") {
		return config, errors.New("Choose the extracted soloist.exe and run term-player.exe setup again")
	}
	id, err := prompt(reader, "Spotify Developer Client ID", config.ClientID)
	if err != nil {
		return config, err
	}
	if !validClientID(id) {
		return config, errors.New("Use the 32-character Spotify Client ID from the Developer Dashboard")
	}
	if err := configureSoloistKey(); err != nil {
		return config, err
	}

	config.SoloistPath, config.ClientID = path, id
	if config.DeviceName == "" {
		config.DeviceName = newDeviceName()
	}
	return config, saveSettings(directory, config)
}

func configureSoloistKey() error {
	present, err := loadSecret(soloistKeyTarget)
	if err != nil {
		return err
	}
	if len(present) == 0 {
		fmt.Print("Soloist API key (hidden): ")
	} else {
		fmt.Print("Soloist API key (hidden, Enter keeps the saved key): ")
	}
	key, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Println()
	if err != nil {
		return fmt.Errorf("read Soloist key: %w", err)
	}
	key = []byte(strings.TrimSpace(string(key)))
	if len(key) == 0 {
		if len(present) > 0 {
			return nil
		}
		return errors.New("A Soloist API key is required. Run term-player.exe soloist-key to try again")
	}
	return saveSecret(soloistKeyTarget, key)
}

func prompt(input *bufio.Reader, label, previous string) (string, error) {
	if previous != "" {
		fmt.Printf("%s [%s]: ", label, previous)
	} else {
		fmt.Print(label + ": ")
	}
	line, err := input.ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", err
	}
	if line = strings.TrimSpace(line); line == "" {
		return previous, nil
	}
	return line, nil
}

func loadStartupToken(load, renew func() (spotify.Token, error)) (spotify.Token, error) {
	token, err := load()
	if err != nil && !errors.Is(err, spotify.ErrSignIn) {
		return spotify.Token{}, err
	}
	if err == nil && token.Refresh != "" {
		return token, nil
	}
	return renew()
}

func signIn(ctx context.Context, config settings) (spotify.Token, error) {
	fmt.Println("Complete Spotify sign-in in your browser.")
	token, err := spotify.Login(ctx, config.ClientID, openBrowser)
	if err != nil {
		return spotify.Token{}, err
	}
	if token.Refresh == "" {
		return spotify.Token{}, errors.New("Spotify did not issue a refresh token. Run term-player.exe login to try again")
	}
	if err := config.saveToken(token); err != nil {
		return spotify.Token{}, err
	}
	fmt.Println("Spotify sign-in saved.")
	return token, nil
}

func openBrowser(url string) error {
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}

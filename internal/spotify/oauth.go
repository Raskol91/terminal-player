package spotify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const RedirectURI = "http://127.0.0.1:18973/callback"

const scopes = "user-library-read playlist-read-private playlist-read-collaborative user-read-playback-state user-modify-playback-state"
const playlistEditScopes = "playlist-modify-private playlist-modify-public"
const libraryEditScope = "user-library-modify"

var ErrSignIn = errors.New("Spotify sign-in is required. Run term-player.exe login")

type Token struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Expires time.Time `json:"expires"`
	Scope   string    `json:"scope,omitempty"`
}

type Auth struct {
	clientID string
	current  Token
	save     func(Token) error
	mu       sync.Mutex
}

func NewAuth(clientID string, token Token, save func(Token) error) *Auth {
	return &Auth{clientID: clientID, current: token, save: save}
}

func (a *Auth) Access(ctx context.Context, rejected string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current.Access != "" && a.current.Access != rejected && time.Until(a.current.Expires) > 45*time.Second {
		return a.current.Access, nil
	}
	if a.current.Refresh == "" {
		return "", ErrSignIn
	}
	fresh, err := exchange(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {a.current.Refresh},
		"client_id":     {a.clientID},
	})
	if err != nil {
		return "", err
	}
	if fresh.Refresh == "" {
		fresh.Refresh = a.current.Refresh
	}
	if fresh.Scope == "" {
		fresh.Scope = a.current.Scope
	}
	a.current = fresh
	if err := a.save(fresh); err != nil {
		return "", fmt.Errorf("save Spotify sign-in: %w", err)
	}
	return fresh.Access, nil
}

func (t Token) hasScopes(required string) bool {
	granted := strings.Fields(t.Scope)
	for _, scope := range strings.Fields(required) {
		if !slices.Contains(granted, scope) {
			return false
		}
	}
	return true
}

func (a *Auth) hasScopes(required string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.current.hasScopes(required)
}

func (a *Auth) authorizeEdits(ctx context.Context, required string, openBrowser func(string) error) error {
	a.mu.Lock()
	current := a.current
	a.mu.Unlock()
	if current.hasScopes(required) {
		return nil
	}
	var requested []string
	for _, scope := range strings.Fields(scopes + " " + current.Scope + " " + required) {
		if !slices.Contains(requested, scope) {
			requested = append(requested, scope)
		}
	}
	scope := strings.Join(requested, " ")
	token, err := login(ctx, a.clientID, scope, openBrowser)
	if err != nil {
		return err
	}
	if !token.hasScopes(scope) || token.Refresh == "" {
		return errors.New("Spotify did not grant the requested editing access")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.save(token); err != nil {
		return fmt.Errorf("save Spotify editing access: %w", err)
	}
	a.current = token
	return nil
}

type callbackResult struct {
	code string
	err  error
}

func Login(ctx context.Context, clientID string, openBrowser func(string) error) (Token, error) {
	return login(ctx, clientID, scopes, openBrowser)
}

func login(ctx context.Context, clientID, scope string, openBrowser func(string) error) (Token, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	listener, err := net.Listen("tcp4", "127.0.0.1:18973")
	if err != nil {
		return Token{}, fmt.Errorf("Spotify sign-in needs local port 18973: %w", err)
	}
	defer listener.Close()

	state, verifier := randomURLString(), randomURLString()
	challenge := sha256.Sum256([]byte(verifier))
	result := make(chan callbackResult, 1)
	var once sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
			http.Error(w, "This sign-in link is no longer valid. Return to Terminal Player.", http.StatusBadRequest)
			return
		}
		response := callbackResult{code: query.Get("code")}
		message := "Spotify responded. Return to Windows Terminal to finish sign-in."
		if response.code == "" || query.Get("error") != "" {
			response.err = errors.New("Spotify sign-in was declined")
			message = "Spotify sign-in was canceled. Return to Windows Terminal."
		}
		fmt.Fprintln(w, message)
		once.Do(func() { result <- response })
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	defer server.Close()
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()

	query := url.Values{
		"client_id":             {clientID},
		"response_type":         {"code"},
		"redirect_uri":          {RedirectURI},
		"state":                 {state},
		"scope":                 {scope},
		"code_challenge_method": {"S256"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if err := openBrowser("https://accounts.spotify.com/authorize?" + query.Encode()); err != nil {
		return Token{}, fmt.Errorf("open the Spotify sign-in page: %w", err)
	}
	select {
	case response := <-result:
		if response.err != nil {
			return Token{}, response.err
		}
		token, err := exchange(ctx, url.Values{
			"grant_type":    {"authorization_code"},
			"code":          {response.code},
			"redirect_uri":  {RedirectURI},
			"code_verifier": {verifier},
			"client_id":     {clientID},
		})
		if token.Scope == "" && err == nil {
			token.Scope = scope
		}
		return token, err
	case <-ctx.Done():
		return Token{}, errors.New("Spotify sign-in timed out or was canceled")
	case err := <-serverErr:
		return Token{}, fmt.Errorf("listen for Spotify sign-in: %w", err)
	}
}

func randomURLString() string {
	bytes := make([]byte, 32)
	rand.Read(bytes)
	return base64.RawURLEncoding.EncodeToString(bytes)
}

var accountsHTTP = &http.Client{Timeout: 12 * time.Second, CheckRedirect: rejectRedirect}

func exchange(ctx context.Context, values url.Values) (Token, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://accounts.spotify.com/api/token", strings.NewReader(values.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := accountsHTTP.Do(req)
	if err != nil {
		return Token{}, fmt.Errorf("reach Spotify sign-in: %w", err)
	}
	defer res.Body.Close()

	var reply struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
		Scope   string `json:"scope"`
		Error   string `json:"error"`
	}
	if err := decode(res, &reply); err != nil {
		return Token{}, fmt.Errorf("read Spotify sign-in response (HTTP %d)", res.StatusCode)
	}
	if reply.Error == "invalid_grant" || res.StatusCode == http.StatusUnauthorized {
		return Token{}, ErrSignIn
	}
	if res.StatusCode != http.StatusOK || reply.Access == "" || reply.Expires <= 0 {
		return Token{}, fmt.Errorf("Spotify sign-in failed (HTTP %d). Check your Developer app and its redirect URI", res.StatusCode)
	}
	return Token{Access: reply.Access, Refresh: reply.Refresh, Scope: reply.Scope, Expires: time.Now().Add(time.Duration(reply.Expires) * time.Second)}, nil
}

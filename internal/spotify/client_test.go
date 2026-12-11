package spotify

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLibraryAndDeviceTarget(t *testing.T) {
	playRequests := make(chan Start, 1)
	queueRequests := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer library-token" {
			t.Error("missing library authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/me/tracks":
			if r.URL.Query().Get("offset") != "50" {
				t.Errorf("wrong page: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, `{"items":[{"track":{"id":"one","name":"One","type":"track"}},{"track":null},{"track":{"id":"two","name":"Two","type":"track"}}],"limit":50,"offset":50,"next":"https://api.spotify.com/v1/me/tracks?offset=100"}`)
		case "/albums/album-id/tracks":
			fmt.Fprint(w, `{"items":[{"id":"album-track","name":"Album song","type":"track"}],"limit":50,"offset":0}`)
		case "/playlists/mine/items":
			fmt.Fprint(w, `{"items":[{"item":{"id":"one","name":"One","type":"track"}},{"item":{"name":"Local","uri":"spotify:local:file","is_local":true}},{"item":{"id":"three","name":"Three","type":"track"}}],"limit":50,"offset":0}`)
		case "/playlists/followed/items":
			w.WriteHeader(http.StatusForbidden)
		case "/me/player/devices":
			fmt.Fprint(w, `{"devices":[{"id":"wrong","name":"Phone","is_active":true},{"id":"windows-device","name":"Terminal Player fixed","is_active":false}]}`)
		case "/me/player/play":
			if r.Method != http.MethodPut || r.URL.Query().Get("device_id") != "windows-device" {
				t.Errorf("playback must target the paired Windows device: %s %s", r.Method, r.URL)
			}
			var requestBody Start
			if err := json.NewDecoder(r.Body).Decode(&requestBody); err != nil {
				t.Error(err)
			}
			select {
			case playRequests <- requestBody:
			default:
				t.Error("unexpected additional playback request")
			}
			w.WriteHeader(http.StatusNoContent)
		case "/me/player/queue":
			if r.Method != http.MethodPost || r.URL.Query().Get("device_id") != "windows-device" {
				t.Errorf("queue request must target the paired Windows device: %s %s", r.Method, r.URL)
			}
			select {
			case queueRequests <- r.URL.Query().Get("uri"):
			default:
				t.Error("unexpected additional queue request")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected API path: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	api := &Client{base: server.URL, http: server.Client(), access: staticAccess}
	ctx := t.Context()
	liked, err := api.List(ctx, Item{Kind: LikedSongs}, 50)
	if err != nil || len(liked.Items) != 2 || liked.Items[1].Position != 52 || liked.Next != 100 {
		t.Fatalf("wrong Liked Songs page: %+v (%v)", liked, err)
	}
	album, err := api.List(ctx, Item{Kind: Album, ID: "album-id", Title: "Album", Cover: "album-cover"}, 0)
	if err != nil || len(album.Items) != 1 || album.Items[0].Cover != "album-cover" {
		t.Fatalf("wrong album page: %+v (%v)", album, err)
	}
	playlist, err := api.List(ctx, Item{Kind: Playlist, ID: "mine"}, 0)
	if err != nil || len(playlist.Items) != 3 || playlist.Items[1].Playable || playlist.Items[2].Position != 2 {
		t.Fatalf("wrong playlist page: %+v (%v)", playlist, err)
	}
	followed, err := api.List(ctx, Item{Kind: Playlist, ID: "followed"}, 0)
	if err != nil || !followed.Limited {
		t.Fatalf("expected a playable collection with restricted item access: %+v (%v)", followed, err)
	}

	target := Start{Context: "spotify:playlist:mine", Offset: &Position{Index: new(2)}}
	if err := api.Play(ctx, "Terminal Player fixed", target); err != nil {
		t.Fatal(err)
	}
	select {
	case request := <-playRequests:
		if !reflect.DeepEqual(request, target) {
			t.Fatalf("wrong start request: %+v", request)
		}
	default:
		t.Fatal("expected a playback request")
	}
	if err := api.Play(ctx, "Unpaired name", Start{URIs: []string{"spotify:track:one"}}); err == nil {
		t.Fatal("expected an explicit missing-device error")
	}
	trackURI := "spotify:track:6rqhFgbbKwnb9MLmUQDhG6"
	if err := api.AddToQueue(ctx, "Terminal Player fixed", trackURI); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-queueRequests:
		if got != trackURI {
			t.Fatalf("queued %q, want %q", got, trackURI)
		}
	default:
		t.Fatal("expected a Spotify queue request")
	}
}

func staticAccess(context.Context, string) (string, error) { return "library-token", nil }

func TestSaveTrackRequiresLibraryPermissionAndUsesSpotifyLibrary(t *testing.T) {
	const trackURI = "spotify:track:6rqhFgbbKwnb9MLmUQDhG6"
	var saves atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		saves.Add(1)
		if r.Method != http.MethodPut || r.URL.Path != "/me/library" || r.URL.Query().Get("uris") != trackURI {
			t.Errorf("unexpected library request: %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	auth := &Auth{current: Token{Scope: scopes + " " + playlistEditScopes}}
	api := &Client{base: server.URL, http: server.Client(), access: staticAccess, auth: auth}
	if err := api.SaveLibraryTrack(t.Context(), trackURI); !errors.Is(err, ErrLibraryEditAccess) || saves.Load() != 0 {
		t.Fatalf("should ask for library write access before saving: %v", err)
	}
	auth.current.Scope += " " + libraryEditScope
	if err := api.SaveLibraryTrack(t.Context(), trackURI); err != nil || saves.Load() != 1 {
		t.Fatalf("should make one library save request: %v", err)
	}
}

func TestCatalogSearchUsesSpotifyPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path != "/search" || query.Get("q") != "Björk & friends" ||
			query.Get("type") != "track,album,playlist" || query.Get("limit") != "10" || query.Get("offset") != "10" {
			t.Errorf("unexpected catalog search request: %s", r.URL)
		}
		fmt.Fprint(w, `{
			"tracks":{"items":[{"id":"t1","name":"Song","type":"track"}],"next":"page-3"},
			"albums":{"items":[{"id":"a1","name":"Album","type":"album"}]},
			"playlists":{"items":[null,{"id":"p1","name":"Playlist","type":"playlist"}]}
		}`)
	}))
	defer server.Close()
	api := &Client{base: server.URL, http: server.Client(), access: staticAccess}
	page, err := api.Search(t.Context(), "Björk & friends", 10)
	if err != nil || page.Previous != 0 || page.Next != 20 || len(page.Items) != 3 {
		t.Fatalf("wrong catalog results: %+v (%v)", page, err)
	}
	for index, want := range []Kind{Track, Album, Playlist} {
		if page.Items[index].Kind != want || !page.Items[index].Playable {
			t.Fatalf("wrong catalog item: %+v", page.Items[index])
		}
	}
}

func TestArtistFollowupsUseTheSelectedArtistAndSkipDuplicates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		switch r.URL.Path {
		case "/artists/artist-id/albums":
			if query.Get("include_groups") != "album" {
				t.Errorf("unexpected discography query: %s", r.URL)
			}
			fmt.Fprint(w, `{"items":[{"id":"album-id","name":"The album"}]}`)
			return
		case "/albums/album-id/tracks":
			fmt.Fprint(w, `{"items":[
				{"id":"other-pressing","name":"Quiet Lights","artists":[{"id":"artist-id"}]},
				{"id":"deep-cut","name":"City Streets","artists":[{"id":"artist-id"}]}
			]}`)
			return
		}
		if r.URL.Path != "/search" || query.Get("limit") != "10" {
			t.Errorf("unexpected search request: %s", r.URL)
		}
		if query.Get("q") == "Quiet Lights" && query.Get("type") == "track,album,playlist" {
			fmt.Fprint(w, `{"tracks":{"items":[{"id":"seed","name":"Quiet Lights","artists":[{"id":"artist-id","name":"June Static"},{"id":"guest-id","name":"Guest"}]}]}}`)
			return
		}
		if query.Get("q") != `artist:"June Static"` || query.Get("type") != "track" {
			t.Errorf("expected a track search for the first credited artist: %s", r.URL)
		}
		switch query.Get("offset") {
		case "0":
			fmt.Fprint(w, `{"tracks":{"next":"page-2","items":[
				null,
				{"id":"seed","name":"Quiet Lights","artists":[{"id":"artist-id"}]},
				{"id":"seed-copy","name":" quiet  lights ","artists":[{"id":"artist-id"}]},
				{"id":"same-artist-name","name":"Different artist","artists":[{"id":"namesake","name":"June Static"}]},
				{"id":"unavailable","name":"Unavailable song","artists":[{"id":"artist-id"}],"is_playable":false},
				{"id":"first","name":"Half Light","artists":[{"id":"artist-id"}]}
			]}}`)
		case "10":
			fmt.Fprint(w, `{"tracks":{"items":[
				{"id":"first","name":"Another title","artists":[{"id":"artist-id"}]},
				{"id":"copy","name":"Half Light","artists":[{"id":"artist-id"}]},
				{"id":"second","name":"North Line","artists":[{"id":"collaborator"},{"id":"artist-id"}]}
			]}}`)
		default:
			t.Errorf("unexpected offset: %s", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	api := &Client{base: server.URL, http: server.Client(), access: staticAccess}
	page, err := api.Search(t.Context(), "Quiet Lights", 0)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("could not load the seed track: %v, %v", page, err)
	}
	want := []string{"spotify:track:first", "spotify:track:second", "spotify:track:deep-cut"}
	if got := api.ArtistFollowups(t.Context(), page.Items[0]); !reflect.DeepEqual(got, want) {
		t.Fatalf("artist follow-ups = %v, want %v", got, want)
	}
}

func TestRefreshThenReportRevokedSignIn(t *testing.T) {
	var calls []string
	var lock sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		lock.Lock()
		calls = append(calls, req.Header.Get("Authorization"))
		lock.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	api := &Client{base: server.URL, http: server.Client(), access: func(_ context.Context, rejected string) (string, error) {
		if rejected == "" {
			return "old", nil
		}
		return "renewed", nil
	}}
	_, err := api.List(t.Context(), Item{Kind: LikedSongs}, 0)
	lock.Lock()
	defer lock.Unlock()
	if !errors.Is(err, ErrSignIn) || !reflect.DeepEqual(calls, []string{"Bearer old", "Bearer renewed"}) {
		t.Fatalf("expected one refresh attempt and a sign-in error: %v (%v)", calls, err)
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (transport testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestOAuthRefreshPersistsRotatedToken(t *testing.T) {
	mockAccounts(t, func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Error(err)
		}
		if req.Form.Get("grant_type") != "refresh_token" || req.Form.Get("refresh_token") != "previous-refresh" || req.Form.Get("client_secret") != "" {
			t.Errorf("unexpected PKCE refresh fields: %v", req.Form)
		}
		fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
	})
	var stored Token
	auth := NewAuth("app", Token{Access: "old", Refresh: "previous-refresh", Expires: time.Now().Add(-time.Minute), Scope: playlistEditScopes}, func(token Token) error {
		stored = token
		return nil
	})
	token, err := auth.Access(t.Context(), "")
	if err != nil || token != "new-access" || stored.Refresh != "new-refresh" || !stored.hasScopes(playlistEditScopes) || time.Until(stored.Expires) < 59*time.Minute {
		t.Fatalf("refresh was not stored: %q %+v (%v)", token, stored, err)
	}
}

func TestOAuthLoginBindsCallbackToTheBrowserSession(t *testing.T) {
	browserChallenge := make(chan string, 1)
	wantScope := scopes
	mockAccounts(t, func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Error(err)
		}
		verifier := req.Form.Get("code_verifier")
		hash := sha256.Sum256([]byte(verifier))
		if expected := <-browserChallenge; len(verifier) < 43 || expected != base64.RawURLEncoding.EncodeToString(hash[:]) {
			t.Error("browser challenge did not match the token exchange")
		}
		if req.Form.Get("grant_type") != "authorization_code" || req.Form.Get("code") != "valid-code" || req.Form.Get("redirect_uri") != RedirectURI {
			t.Error("unexpected code exchange")
		}
		fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3600}`)
	})
	open := func(authURL string) error {
		address, err := url.Parse(authURL)
		if err != nil {
			return err
		}
		query := address.Query()
		if query.Get("code_challenge_method") != "S256" || query.Get("state") == "" || query.Get("scope") != wantScope {
			return fmt.Errorf("invalid OAuth authorization request")
		}
		browserChallenge <- query.Get("code_challenge")
		browser := &http.Client{Timeout: 2 * time.Second}
		for _, callback := range []struct {
			state, code string
			status      int
		}{{"wrong-state", "rejected", 400}, {query.Get("state"), "valid-code", 200}} {
			target := RedirectURI + "?" + url.Values{"state": {callback.state}, "code": {callback.code}}.Encode()
			res, err := browser.Get(target)
			if err != nil {
				return err
			}
			res.Body.Close()
			if res.StatusCode != callback.status {
				return fmt.Errorf("callback returned %d, wanted %d", res.StatusCode, callback.status)
			}
		}
		return nil
	}
	token, err := Login(t.Context(), "test-client", open)
	if err != nil || token.Refresh != "refresh" || token.hasScopes(playlistEditScopes) || token.hasScopes(libraryEditScope) {
		t.Fatalf("PKCE sign-in failed: %v", err)
	}
	wantScope = scopes + " " + playlistEditScopes
	var stored Token
	auth := NewAuth("test-client", token, func(token Token) error {
		stored = token
		return nil
	})
	api := NewClient(auth)
	if err := api.AuthorizePlaylistEdits(t.Context(), open); err != nil || !auth.hasScopes(playlistEditScopes) || !stored.hasScopes(playlistEditScopes) {
		t.Fatalf("explicit playlist editing grant was not saved: %v", err)
	}
	wantScope += " " + libraryEditScope
	if err := api.AuthorizeLibraryEdits(t.Context(), open); err != nil || !stored.hasScopes(playlistEditScopes+" "+libraryEditScope) {
		t.Fatalf("liking should add permission while retaining playlist edits: %v", err)
	}
}

func mockAccounts(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	address, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	previous := accountsHTTP
	accountsHTTP = &http.Client{Transport: testTransport(func(req *http.Request) (*http.Response, error) {
		req.URL.Scheme, req.URL.Host = address.Scheme, address.Host
		return server.Client().Transport.RoundTrip(req)
	})}
	t.Cleanup(func() {
		accountsHTTP = previous
		server.Close()
	})
}

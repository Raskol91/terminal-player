package spotify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
)

func TestPlaylistMembershipUsesTheLatestSnapshotBeforeAdding(t *testing.T) {
	var snapshot, pages, posts atomic.Int32
	const external = "spotify:track:external"
	const recommendation = "spotify:track:recommendation"
	const repeated = "spotify:track:repeated"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/playlists/mine":
			if r.URL.Query().Get("fields") != "snapshot_id" {
				t.Errorf("expected a lightweight snapshot check: %s", r.URL)
			}
			fmt.Fprintf(w, `{"snapshot_id":"v%d"}`, snapshot.Load())
		case r.Method == http.MethodGet && r.URL.Path == "/playlists/mine/items":
			pages.Add(1)
			if r.URL.Query().Get("offset") == "0" {
				fmt.Fprintf(w, `{"offset":0,"limit":50,"next":"second-page","items":[{"item":null},{"item":{"uri":%q}}]}`, repeated)
				return
			}
			if r.URL.Query().Get("offset") != "50" {
				t.Errorf("wrong playlist page: %s", r.URL)
			}
			fmt.Fprintf(w, `{"offset":50,"limit":50,"items":[{"item":{"uri":"spotify:track:relinked","linked_from":{"uri":"spotify:track:original"}}},{"item":{"uri":%q}}`, repeated)
			if snapshot.Load() >= 1 {
				fmt.Fprintf(w, `,{"track":{"uri":%q}}`, external)
			}
			if snapshot.Load() >= 2 {
				fmt.Fprintf(w, `,{"item":{"uri":%q}}`, recommendation)
			}
			fmt.Fprint(w, `]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/playlists/mine/items":
			posts.Add(1)
			var body struct{ URIs []string }
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !slices.Equal(body.URIs, []string{recommendation}) {
				t.Errorf("unexpected add body: %+v (%v)", body, err)
			}
			snapshot.Add(1)
			w.WriteHeader(http.StatusCreated)
		default:
			t.Errorf("unexpected Spotify request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	api := &Client{base: server.URL, http: server.Client(), access: staticAccess, auth: &Auth{}}
	ctx := t.Context()
	if added, err := api.AddPlaylistTrack(ctx, "mine", recommendation); added || !errors.Is(err, ErrPlaylistEditAccess) {
		t.Fatalf("playlist changes should require permission: %v, %v", added, err)
	}
	api.auth.current.Scope = playlistEditScopes
	if offset, found, err := api.PlaylistTrackPage(ctx, "mine", "spotify:track:original"); !found || offset != 50 || err != nil {
		t.Fatalf("playlist member on a later page was missed: %d, %v, %v", offset, found, err)
	}
	if offset, found, err := api.PlaylistTrackPage(ctx, "mine", repeated); !found || offset != 0 || err != nil {
		t.Fatalf("a repeated track should resolve to the first page: %d, %v, %v", offset, found, err)
	}
	if contains, err := api.PlaylistContains(ctx, "mine", external); contains || err != nil || pages.Load() != 2 {
		t.Fatalf("unchanged playlist should reuse its index: %v, %v (%d page requests)", contains, err, pages.Load())
	}
	snapshot.Store(1)
	if added, err := api.AddPlaylistTrack(ctx, "mine", external); added || err != nil || posts.Load() != 0 {
		t.Fatalf("a track added from another device should be skipped: %v, %v (%d POSTs)", added, err, posts.Load())
	}
	if added, err := api.AddPlaylistTrack(ctx, "mine", recommendation); !added || err != nil || posts.Load() != 1 {
		t.Fatalf("missing track should be appended once: %v, %v (%d POSTs)", added, err, posts.Load())
	}
	if added, err := api.AddPlaylistTrack(ctx, "mine", recommendation); added || err != nil || posts.Load() != 1 {
		t.Fatalf("retry should recognize the existing track: %v, %v (%d POSTs)", added, err, posts.Load())
	}
}

func TestRestrictedPlaylistCannotBeWritten(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("unexpected mutation: %s %s", r.Method, r.URL)
		case r.URL.Path == "/playlists/followed":
			fmt.Fprint(w, `{"snapshot_id":"v1"}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	api := &Client{base: server.URL, http: server.Client(), access: staticAccess, auth: &Auth{current: Token{Scope: playlistEditScopes}}}
	if added, err := api.AddPlaylistTrack(t.Context(), "followed", "spotify:track:target"); added || err == nil {
		t.Fatalf("cannot write when Spotify restricts membership checks: %v, %v", added, err)
	}
}

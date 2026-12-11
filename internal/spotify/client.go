package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pageSize          = 50
	searchPageSize    = 10
	maxSearchOffset   = 1000
	artistQueueSize   = 20
	artistSearchPages = 3
	artistAlbumLimit  = 4
)

type Kind string

const (
	LikedSongs Kind = "liked"
	Albums     Kind = "albums"
	Playlists  Kind = "playlists"
	Album      Kind = "album"
	Playlist   Kind = "playlist"
	Track      Kind = "track"
)

type Item struct {
	Kind              Kind
	ID                string
	URI               string
	LinkedFromURI     string
	Title             string
	Artist            string
	PrimaryArtistID   string
	PrimaryArtistName string
	Album             string
	Cover             string
	DurationMS        int
	Position          int
	Playable          bool
}

type Page struct {
	Items    []Item
	Offset   int
	Previous int
	Next     int
	Limited  bool
}

type Start struct {
	Context string    `json:"context_uri,omitempty"`
	URIs    []string  `json:"uris,omitempty"`
	Offset  *Position `json:"offset,omitempty"`
}

type Position struct {
	Index *int   `json:"position,omitempty"`
	URI   string `json:"uri,omitempty"`
}

type Client struct {
	base   string
	http   *http.Client
	access func(context.Context, string) (string, error)
	auth   *Auth

	playlistMu sync.Mutex
	playlist   playlistIndex
}

func NewClient(auth *Auth) *Client {
	return &Client{
		base:   "https://api.spotify.com/v1",
		http:   &http.Client{Timeout: 12 * time.Second, CheckRedirect: rejectRedirect},
		access: auth.Access,
		auth:   auth,
	}
}

type paged[T any] struct {
	Items  []T    `json:"items"`
	Next   string `json:"next"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

type apiItem struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	URI     string    `json:"uri"`
	Type    string    `json:"type"`
	Artists []apiItem `json:"artists"`
	Album   *apiItem  `json:"album"`
	Images  []struct {
		URL string `json:"url"`
	} `json:"images"`
	DurationMS   int               `json:"duration_ms"`
	Local        bool              `json:"is_local"`
	Playable     *bool             `json:"is_playable"`
	Restrictions map[string]string `json:"restrictions"`
	LinkedFrom   *struct {
		URI string `json:"uri"`
	} `json:"linked_from"`
}

type wrapper struct {
	Item  *apiItem `json:"item"`
	Track *apiItem `json:"track"`
	Album *apiItem `json:"album"`
	Local bool     `json:"is_local"`
}

func (c *Client) List(ctx context.Context, collection Item, offset int) (Page, error) {
	path := "/me/tracks"
	switch collection.Kind {
	case Albums:
		path = "/me/albums"
	case Playlists:
		path = "/me/playlists"
	case Album:
		path = "/albums/" + url.PathEscape(collection.ID) + "/tracks"
	case Playlist:
		path = playlistPath(collection.ID) + "/items"
	}
	path += fmt.Sprintf("?limit=%d&offset=%d", pageSize, offset)
	switch collection.Kind {
	case Playlists, Album:
		var reply paged[apiItem]
		if err := c.request(ctx, http.MethodGet, path, nil, &reply); err != nil {
			return Page{}, err
		}
		page := getPage(reply)
		for index, value := range reply.Items {
			kind := Playlist
			if collection.Kind == Album {
				kind = Track
			}
			item := toItem(value, kind, reply.Offset+index)
			if collection.Kind == Album {
				item.Album, item.Cover = collection.Title, collection.Cover
			}
			page.Items = append(page.Items, item)
		}
		return page, nil
	default:
		var reply paged[wrapper]
		err := c.request(ctx, http.MethodGet, path, nil, &reply)
		var status *StatusError
		if collection.Kind == Playlist && errors.As(err, &status) && status.Code == http.StatusForbidden {
			return Page{Limited: true}, nil
		}
		if err != nil {
			return Page{}, err
		}
		page := getPage(reply)
		for index, value := range reply.Items {
			entry, kind := value.Item, Track
			if entry == nil {
				entry = value.Track
			}
			if collection.Kind == Albums {
				entry, kind = value.Album, Album
			}
			if entry == nil {
				continue
			}
			item := toItem(*entry, kind, reply.Offset+index)
			item.Playable = item.Playable && !value.Local
			page.Items = append(page.Items, item)
		}
		return page, nil
	}
}

func getPage[T any](reply paged[T]) Page {
	step := reply.Limit
	if step <= 0 {
		step = pageSize
	}
	page := Page{Offset: reply.Offset, Previous: max(0, reply.Offset-step), Next: -1}
	if reply.Next != "" && reply.Limit > 0 && len(reply.Items) > 0 {
		page.Next = reply.Offset + reply.Limit
	}
	return page
}

type searchResults struct {
	Tracks    paged[*apiItem] `json:"tracks"`
	Albums    paged[*apiItem] `json:"albums"`
	Playlists paged[*apiItem] `json:"playlists"`
}

func (c *Client) search(ctx context.Context, query, kinds string, offset int) (searchResults, error) {
	params := url.Values{
		"q":      {query},
		"type":   {kinds},
		"limit":  {strconv.Itoa(searchPageSize)},
		"offset": {strconv.Itoa(offset)},
	}
	var reply searchResults
	err := c.request(ctx, http.MethodGet, "/search?"+params.Encode(), nil, &reply)
	return reply, err
}

func (c *Client) Search(ctx context.Context, query string, offset int) (Page, error) {
	reply, err := c.search(ctx, query, "track,album,playlist", offset)
	if err != nil {
		return Page{}, err
	}
	page := Page{Offset: offset, Previous: max(0, offset-searchPageSize), Next: -1}
	for _, section := range []struct {
		kind    Kind
		results paged[*apiItem]
	}{{Track, reply.Tracks}, {Album, reply.Albums}, {Playlist, reply.Playlists}} {
		for _, value := range section.results.Items {
			if value != nil {
				page.Items = append(page.Items, toItem(*value, section.kind, 0))
			}
		}
		if section.results.Next != "" && offset+searchPageSize <= maxSearchOffset {
			page.Next = offset + searchPageSize
		}
	}
	return page, nil
}

// ArtistFollowups returns playable tracks from the selected track's primary
// artist. When search mostly returns duplicate releases, browse the artist's
// albums for more songs. A failed lookup leaves any earlier matches usable.
func (c *Client) ArtistFollowups(ctx context.Context, seed Item) []string {
	if seed.PrimaryArtistID == "" || seed.PrimaryArtistName == "" {
		return nil
	}
	titleKey := func(title string) string {
		return strings.ToLower(strings.Join(strings.Fields(title), " "))
	}
	seenURIs := map[string]bool{seed.URI: true}
	seenTitles := map[string]bool{titleKey(seed.Title): true}
	var uris []string
	addTracks := func(items []*apiItem) {
		for _, value := range items {
			if len(uris) == artistQueueSize {
				return
			}
			if value == nil || !slices.ContainsFunc(value.Artists, func(artist apiItem) bool {
				return artist.ID == seed.PrimaryArtistID
			}) {
				continue
			}
			item := toItem(*value, Track, 0)
			title := titleKey(item.Title)
			if !item.Playable || seenURIs[item.URI] || seenTitles[title] {
				continue
			}
			uris = append(uris, item.URI)
			seenURIs[item.URI], seenTitles[title] = true, true
		}
	}
	query := "artist:" + strconv.Quote(seed.PrimaryArtistName)
	for offset := 0; offset < artistSearchPages*searchPageSize; offset += searchPageSize {
		reply, err := c.search(ctx, query, "track", offset)
		if err != nil {
			return uris
		}
		addTracks(reply.Tracks.Items)
		if len(uris) == artistQueueSize {
			return uris
		}
		if reply.Tracks.Next == "" {
			break
		}
	}

	var albums paged[apiItem]
	path := fmt.Sprintf("/artists/%s/albums?include_groups=album&limit=%d", url.PathEscape(seed.PrimaryArtistID), searchPageSize)
	if err := c.request(ctx, http.MethodGet, path, nil, &albums); err != nil {
		return uris
	}
	seenAlbums := make(map[string]bool)
	for _, album := range albums.Items {
		if len(uris) == artistQueueSize || len(seenAlbums) == artistAlbumLimit || ctx.Err() != nil {
			break
		}
		title := titleKey(album.Name)
		if album.ID == "" || seenAlbums[title] {
			continue
		}
		seenAlbums[title] = true
		var tracks paged[*apiItem]
		path := fmt.Sprintf("/albums/%s/tracks?limit=%d", url.PathEscape(album.ID), pageSize)
		if err := c.request(ctx, http.MethodGet, path, nil, &tracks); err == nil {
			addTracks(tracks.Items)
		} else {
			var status *StatusError
			if errors.As(err, &status) && status.Code == http.StatusTooManyRequests {
				break
			}
		}
	}
	return uris
}

func toItem(value apiItem, kind Kind, position int) Item {
	uri := value.URI
	if uri == "" && value.ID != "" {
		uri = "spotify:" + string(kind) + ":" + value.ID
	}
	item := Item{
		Kind: kind, ID: value.ID, URI: uri, Title: value.Name,
		DurationMS: value.DurationMS, Position: position, Cover: value.cover(),
		Playable: uri != "" && !value.Local && len(value.Restrictions) == 0 &&
			(value.Playable == nil || *value.Playable) && (value.Type == "" || value.Type == string(kind)),
	}
	if kind == Track && len(value.Artists) > 0 {
		item.PrimaryArtistID, item.PrimaryArtistName = value.Artists[0].ID, value.Artists[0].Name
	}
	if value.LinkedFrom != nil {
		item.LinkedFromURI = value.LinkedFrom.URI
	}
	for _, artist := range value.Artists {
		if artist.Name != "" {
			if item.Artist != "" {
				item.Artist += ", "
			}
			item.Artist += artist.Name
		}
	}
	if value.Album != nil {
		item.Album, item.Cover = value.Album.Name, value.Album.cover()
	}
	if item.Title == "" {
		item.Title = "Unavailable"
	}
	return item
}

func (a apiItem) cover() string {
	if len(a.Images) > 0 {
		return a.Images[0].URL
	}
	return ""
}

func (c *Client) Track(ctx context.Context, id string) (Item, error) {
	var reply apiItem
	err := c.request(ctx, http.MethodGet, "/tracks/"+url.PathEscape(id), nil, &reply)
	return toItem(reply, Track, 0), err
}

var ErrLibraryEditAccess = errors.New("Spotify Liked Songs editing access is required")

func (c *Client) AuthorizeLibraryEdits(ctx context.Context, openBrowser func(string) error) error {
	return c.authorizeEdits(ctx, libraryEditScope, openBrowser)
}

func (c *Client) SaveLibraryTrack(ctx context.Context, trackURI string) error {
	if !c.auth.hasScopes(libraryEditScope) {
		return ErrLibraryEditAccess
	}
	err := c.request(ctx, http.MethodPut, "/me/library?uris="+url.QueryEscape(trackURI), nil, nil)
	var status *StatusError
	if errors.As(err, &status) && status.Code == http.StatusForbidden && !c.auth.hasScopes(libraryEditScope) {
		return ErrLibraryEditAccess
	}
	return err
}

func (c *Client) Play(ctx context.Context, deviceName string, start Start) error {
	deviceID, err := c.playbackDeviceID(ctx, deviceName)
	if err != nil {
		return err
	}
	return c.request(ctx, http.MethodPut, "/me/player/play?device_id="+url.QueryEscape(deviceID), start, nil)
}

func (c *Client) AddToQueue(ctx context.Context, deviceName, trackURI string) error {
	deviceID, err := c.playbackDeviceID(ctx, deviceName)
	if err != nil {
		return err
	}
	query := url.Values{"device_id": {deviceID}, "uri": {trackURI}}
	return c.request(ctx, http.MethodPost, "/me/player/queue?"+query.Encode(), nil, nil)
}

func (c *Client) playbackDeviceID(ctx context.Context, deviceName string) (string, error) {
	var reply struct {
		Devices []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			Restricted bool   `json:"is_restricted"`
		} `json:"devices"`
	}
	if err := c.request(ctx, http.MethodGet, "/me/player/devices", nil, &reply); err != nil {
		return "", err
	}
	deviceID := ""
	for _, device := range reply.Devices {
		if device.Name != deviceName || device.Restricted || device.ID == "" {
			continue
		}
		if deviceID != "" {
			return "", errors.New("Spotify reported multiple matching Windows players. Restart Terminal Player and try again")
		}
		deviceID = device.ID
	}
	if deviceID == "" {
		return "", fmt.Errorf("Spotify cannot find %s for this account. Select it in Spotify Devices with the same account", deviceName)
	}
	return deviceID, nil
}

type StatusError struct {
	Code       int
	RetryAfter string
}

func (e *StatusError) Error() string {
	switch e.Code {
	case http.StatusForbidden:
		return "Spotify denied access. Check Premium, the account allowlist, and your Developer app settings"
	case http.StatusNotFound:
		return "Spotify could not find that track, collection, or device"
	case http.StatusTooManyRequests:
		if seconds, err := strconv.Atoi(e.RetryAfter); err == nil && seconds > 0 {
			return fmt.Sprintf("Spotify rate limit reached. Try again in %d seconds", seconds)
		}
		return "Spotify rate limit or app quota reached. Try again later"
	default:
		return fmt.Sprintf("Spotify request failed (HTTP %d). Try again", e.Code)
	}
}

func (c *Client) request(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	rejected := ""
	for attempt := 0; attempt < 2; attempt++ {
		access, err := c.access(ctx, rejected)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+access)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := c.http.Do(req)
		if err != nil {
			return fmt.Errorf("reach Spotify: %w", err)
		}
		if res.StatusCode == http.StatusUnauthorized {
			res.Body.Close()
			rejected = access
			continue
		}
		return readResponse(res, out)
	}
	return ErrSignIn
}

func readResponse(res *http.Response, out any) error {
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return &StatusError{Code: res.StatusCode, RetryAfter: res.Header.Get("Retry-After")}
	}
	if out == nil {
		return nil
	}
	if err := decode(res, out); err != nil {
		return fmt.Errorf("read Spotify response: %w", err)
	}
	return nil
}

func decode(r *http.Response, out any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(out)
}

func rejectRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

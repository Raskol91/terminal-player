package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

var ErrPlaylistEditAccess = errors.New("Spotify playlist editing access is required")

type playlistIndex struct {
	id, snapshot string
	trackPages   map[string]int
}

func playlistPath(id string) string { return "/playlists/" + url.PathEscape(id) }

func (c *Client) PlaylistContains(ctx context.Context, id, trackURI string) (bool, error) {
	_, found, err := c.PlaylistTrackPage(ctx, id, trackURI)
	return found, err
}

// PlaylistTrackPage returns the page offset of the first occurrence of a track.
func (c *Client) PlaylistTrackPage(ctx context.Context, id, trackURI string) (int, bool, error) {
	snapshot, err := c.playlistSnapshot(ctx, id)
	if err != nil {
		return 0, false, err
	}
	for range 2 {
		c.playlistMu.Lock()
		cached := c.playlist
		c.playlistMu.Unlock()
		if cached.id == id && cached.snapshot == snapshot {
			offset, found := cached.trackPages[trackURI]
			return offset, found, nil
		}

		trackPages, err := c.playlistTrackPages(ctx, id)
		if err != nil {
			return 0, false, err
		}
		latest, err := c.playlistSnapshot(ctx, id)
		if err != nil {
			return 0, false, err
		}
		if latest == snapshot {
			c.playlistMu.Lock()
			c.playlist = playlistIndex{id: id, snapshot: snapshot, trackPages: trackPages}
			c.playlistMu.Unlock()
			offset, found := trackPages[trackURI]
			return offset, found, nil
		}
		snapshot = latest
	}
	return 0, false, errors.New("The playlist changed while Spotify was checking it. Try again")
}

func (c *Client) playlistSnapshot(ctx context.Context, id string) (string, error) {
	var reply struct {
		ID string `json:"snapshot_id"`
	}
	if err := c.request(ctx, http.MethodGet, playlistPath(id)+"?fields=snapshot_id", nil, &reply); err != nil {
		return "", err
	}
	if reply.ID == "" {
		return "", errors.New("Spotify did not return a playlist version")
	}
	return reply.ID, nil
}

func (c *Client) playlistTrackPages(ctx context.Context, id string) (map[string]int, error) {
	const fields = "items(item(uri,linked_from(uri)),track(uri,linked_from(uri))),offset,limit,next"
	trackPages := make(map[string]int)
	for offset := 0; ; {
		path := fmt.Sprintf("%s/items?limit=%d&offset=%d&fields=%s", playlistPath(id), pageSize, offset, url.QueryEscape(fields))
		var reply paged[wrapper]
		if err := c.request(ctx, http.MethodGet, path, nil, &reply); err != nil {
			var status *StatusError
			if errors.As(err, &status) && status.Code == http.StatusForbidden {
				return nil, errors.New("Spotify restricts track access for this playlist")
			}
			return nil, err
		}
		page := getPage(reply)
		if reply.Items == nil || reply.Offset != offset || (reply.Next != "" && page.Next <= offset) {
			return nil, errors.New("Spotify returned an incomplete playlist page")
		}
		for _, value := range reply.Items {
			item := value.Item
			if item == nil {
				item = value.Track
			}
			if item == nil {
				continue
			}
			trackURIs := []string{item.URI}
			if item.LinkedFrom != nil {
				trackURIs = append(trackURIs, item.LinkedFrom.URI)
			}
			for _, uri := range trackURIs {
				if _, seen := trackPages[uri]; !seen && strings.HasPrefix(uri, "spotify:track:") {
					trackPages[uri] = offset
				}
			}
		}
		if page.Next < 0 {
			return trackPages, nil
		}
		offset = page.Next
	}
}

func (c *Client) AuthorizePlaylistEdits(ctx context.Context, openBrowser func(string) error) error {
	return c.authorizeEdits(ctx, playlistEditScopes, openBrowser)
}

func (c *Client) authorizeEdits(ctx context.Context, required string, openBrowser func(string) error) error {
	if err := c.auth.authorizeEdits(ctx, required, openBrowser); err != nil {
		return err
	}
	c.playlistMu.Lock()
	c.playlist = playlistIndex{}
	c.playlistMu.Unlock()
	return nil
}

func (c *Client) AddPlaylistTrack(ctx context.Context, id, trackURI string) (bool, error) {
	if !c.auth.hasScopes(playlistEditScopes) {
		return false, ErrPlaylistEditAccess
	}
	// Check the latest version before writing, including edits from other devices.
	found, err := c.PlaylistContains(ctx, id, trackURI)
	if found || err != nil {
		return false, err
	}
	body := struct {
		URIs []string `json:"uris"`
	}{URIs: []string{trackURI}}
	err = c.request(ctx, http.MethodPost, playlistPath(id)+"/items", body, nil)
	var status *StatusError
	if errors.As(err, &status) && status.Code == http.StatusForbidden {
		return false, errors.New("Spotify denied permission to add tracks to this playlist")
	}
	return err == nil, err
}

package soloist

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type Entity struct {
	URI         string `json:"uri"`
	Decorations struct {
		Identity struct {
			Name string `json:"name"`
		} `json:"identity"`
		VisualIdentity struct {
			Cover []struct {
				URL  string `json:"url"`
				Size string `json:"size"`
			} `json:"cover"`
		} `json:"visual_identity"`
		Playback struct {
			DurationMS int `json:"duration_ms"`
		} `json:"playback"`
		Parents  []Entity `json:"parents"`
		Creators []Entity `json:"creators"`
	} `json:"decorations"`
}

func (e Entity) Name() string { return e.Decorations.Identity.Name }

func (e Entity) Artist() string {
	var artists []string
	for _, creator := range e.Decorations.Creators {
		if name := creator.Name(); name != "" {
			artists = append(artists, name)
		}
	}
	return strings.Join(artists, ", ")
}

func (e Entity) Album() string {
	for _, parent := range e.Decorations.Parents {
		if strings.HasPrefix(parent.URI, "spotify:album:") {
			return parent.Name()
		}
	}
	return ""
}

func (e Entity) Cover() string {
	var fallback string
	for _, cover := range e.Decorations.VisualIdentity.Cover {
		if cover.URL == "" {
			continue
		}
		if cover.Size == "default" || cover.Size == "large" {
			return cover.URL
		}
		fallback = cover.URL
	}
	return fallback
}

type Position struct {
	MS          int     `json:"position_ms"`
	TimestampMS int64   `json:"timestamp_ms"`
	Speed       float64 `json:"speed"`
}

type Options struct {
	Shuffle bool   `json:"shuffle"`
	Repeat  string `json:"repeat"`
	Modes   struct {
		ContextEnhancement string `json:"context_enhancement"`
	} `json:"modes"`
}

func (o Options) SmartShuffle() bool {
	return o.Shuffle && o.Modes.ContextEnhancement == "RECOMMENDATION"
}

type QueueEntry struct {
	UID    string `json:"uid"`
	Source string `json:"source"`
	Item   Entity `json:"item"`
}

type Event struct {
	Type     string       `json:"type"`
	Status   string       `json:"status"`
	Item     Entity       `json:"item"`
	Context  Entity       `json:"context"`
	Position Position     `json:"position"`
	Volume   int          `json:"volume"`
	Options  Options      `json:"options"`
	LoggedIn bool         `json:"logged_in"`
	Active   bool         `json:"is_active"`
	Upcoming []QueueEntry `json:"upcoming"`
	Message  string       `json:"message"`
}

type Command struct {
	Type       string `json:"type"`
	Name       string `json:"command"`
	PositionMS *int   `json:"position_ms,omitempty"`
	Volume     *int   `json:"volume,omitempty"`
	Enabled    *bool  `json:"enabled,omitempty"`
	Limit      int    `json:"limit,omitempty"`
}

type Client struct {
	events chan Event
	mu     sync.Mutex
	conn   *websocket.Conn
}

func NewClient() *Client { return &Client{events: make(chan Event, 32)} }

func (c *Client) Events() <-chan Event { return c.events }

func (c *Client) Send(ctx context.Context, commands ...Command) error {
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn == nil {
		return errors.New("Soloist is disconnected")
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, command := range commands {
		command.Type = "command"
		if err := wsjson.Write(ctx, conn, command); err != nil {
			return errors.New("Could not send the playback command to Soloist")
		}
	}
	return nil
}

func (c *Client) listen(ctx context.Context, endpoint string) error {
	dialCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	conn, response, err := websocket.Dial(dialCtx, endpoint, nil)
	cancel()
	if err != nil {
		if response != nil {
			response.Body.Close()
		}
		return err
	}
	conn.SetReadLimit(2 << 20)
	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.conn = nil
		c.mu.Unlock()
		conn.CloseNow()
	}()
	c.emit(ctx, Event{Type: "connected"})
	for {
		var event Event
		if err := wsjson.Read(ctx, conn, &event); err != nil {
			return err
		}
		c.emit(ctx, event)
	}
}

func (c *Client) emit(ctx context.Context, event Event) {
	select {
	case c.events <- event:
	case <-ctx.Done():
	}
}

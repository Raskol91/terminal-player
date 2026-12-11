package soloist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestLocalSocketExchangesRealMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	commands := make(chan Command, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.CloseNow()
		if err := wsjson.Write(ctx, conn, Event{Type: "auth_state", LoggedIn: true}); err != nil {
			t.Error(err)
			return
		}
		var command Command
		if err := wsjson.Read(ctx, conn, &command); err != nil {
			t.Error(err)
			return
		}
		commands <- command
		_ = wsjson.Write(ctx, conn, Event{Type: "options_changed", Options: Options{Shuffle: true}})
	}))
	defer server.Close()
	client := NewClient()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = client.listen(ctx, "ws"+strings.TrimPrefix(server.URL, "http"))
	}()
	defer func() {
		cancel()
		<-done
	}()
	waitEvent := func(kind string) Event {
		t.Helper()
		select {
		case event := <-client.Events():
			if event.Type != kind {
				t.Fatalf("expected %s, got %s", kind, event.Type)
			}
			return event
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return Event{}
		}
	}
	waitEvent("connected")
	if !waitEvent("auth_state").LoggedIn {
		t.Fatal("expected a paired session")
	}
	enabled := true
	if err := client.Send(ctx, Command{Name: "set_shuffle", Enabled: &enabled}); err != nil {
		t.Fatal(err)
	}
	if !waitEvent("options_changed").Options.Shuffle {
		t.Fatal("shuffle event did not reflect the server state")
	}
	if command := <-commands; command.Type != "command" || command.Name != "set_shuffle" || command.Enabled == nil || !*command.Enabled {
		t.Fatalf("wrong Soloist command: %+v", command)
	}
}

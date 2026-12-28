package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/tailnet"
)

// keepalive bounds how long a proxy sees an idle SSE connection. Many
// reverse proxies close one after 60s of silence; a comment frame costs
// nothing and keeps the stream open on a quiet tailnet.
const keepalive = 25 * time.Second

// eventPayload is what a browser receives when the tailnet changes. It is
// deliberately a notification, not the data: the SPA refetches the queries it
// actually has open, so a member never receives the whole tailnet over a
// channel that was opened for their own two devices.
type eventPayload struct {
	Revision uint64 `json:"revision"`
	// Nodes and Users are how big the tailnet is. They are left out for
	// someone who may not see all of it.
	Nodes     int       `json:"nodes,omitempty"`
	Users     int       `json:"users,omitempty"`
	FetchedAt time.Time `json:"fetchedAt"`
}

// mayStream reports whether an account gets the stream at all: one that is
// signed in but waiting for approval, or was rejected, has nothing to follow.
func mayStream(p auth.Principal) bool { return p.User.Active() }

// eventPayloadFor is what one person is told about a change.
func eventPayloadFor(snap tailnet.Snapshot, p auth.Principal) eventPayload {
	out := eventPayload{Revision: snap.Revision, FetchedAt: snap.FetchedAt}

	if p.Can(auth.CapViewAll) {
		out.Nodes, out.Users = len(snap.Nodes), len(snap.Users)
	}

	return out
}

// EventsHandler streams tailnet changes over server-sent events.
//
// SSE rather than WebSocket: the traffic is one-way, it survives ordinary HTTP
// proxies, and browsers reconnect on their own.
//
// Notification changes go down the same stream as a separate "notifications"
// event that carries no data: the browser refetches its own list and count, so
// nobody receives another admin's read state.
func EventsHandler(watcher *tailnet.Watcher, notes *notify.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			http.Error(w, "not signed in", http.StatusUnauthorized)

			return
		}
		if !mayStream(p) {
			http.Error(w, "this account is not approved", http.StatusForbidden)

			return
		}

		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)

			return
		}

		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("Connection", "keep-alive")
		// Nginx buffers proxied responses by default, which holds every
		// event until the buffer fills — indistinguishable from a broken
		// stream.
		h.Set("X-Accel-Buffering", "no")

		w.WriteHeader(http.StatusOK)

		events, unsubscribe := watcher.Subscribe()
		defer unsubscribe()

		// Only admins get notifications; a nil channel never fires.
		var noteEvents <-chan struct{}
		if notes != nil && p.Can(auth.CapManageKeys) {
			ch, stop := notes.Subscribe()
			defer stop()
			noteEvents = ch
		}

		// Send the current state immediately so a browser that connects
		// between changes is not left with an empty view until something
		// happens.
		if snap, err := watcher.Current(); err == nil && snap != nil {
			writeEvent(w, flusher, eventPayloadFor(*snap, p))
		}

		ticker := time.NewTicker(keepalive)
		defer ticker.Stop()

		for {
			select {
			case <-r.Context().Done():
				return

			case snap, open := <-events:
				if !open {
					return
				}

				writeEvent(w, flusher, eventPayloadFor(snap, p))

			case _, open := <-noteEvents:
				if !open {
					noteEvents = nil

					continue
				}

				fmt.Fprint(w, "event: notifications\ndata: {}\n\n")
				flusher.Flush()

			case <-ticker.C:
				fmt.Fprint(w, ": keepalive\n\n")
				flusher.Flush()
			}
		}
	}
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, payload eventPayload) {
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}

	// The id lets a reconnecting browser tell whether it missed anything.
	fmt.Fprintf(w, "id: %d\nevent: tailnet\ndata: %s\n\n", payload.Revision, body)
	flusher.Flush()
}

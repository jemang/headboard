package agent

import (
	"context"
	"sort"
	"strings"

	"github.com/jemang/headboard/internal/sshsync"
)

// Restrict wraps next so keys are written only for the unix users in allow.
// Any other user Headboard asks for is refused with a warning that Headboard
// shows on the row. Clears always pass: taking a key away never needs the
// host's permission. An empty allow list restricts nothing.
func Restrict(allow []string, next Applier) Applier {
	if len(allow) == 0 {
		return next
	}

	allowed := make(map[string]bool, len(allow))
	for _, u := range allow {
		allowed[u] = true
	}

	message := "this host's agent is set to manage only: " + strings.Join(allow, ", ")

	return func(ctx context.Context, h Host, discovered []sshsync.Discovered, targets []sshsync.Target) Result {
		kept := make([]sshsync.Target, len(targets))

		var refused []sshsync.Warning

		for i, t := range targets {
			kept[i] = t
			kept[i].Users = make(map[string][]string, len(t.Users))

			for u, lines := range t.Users {
				if allowed[u] {
					kept[i].Users[u] = lines

					continue
				}

				refused = append(refused, sshsync.Warning{Ref: t.Ref, UnixUser: u, Message: message})
			}
		}

		sort.Slice(refused, func(i, j int) bool {
			if refused[i].Ref != refused[j].Ref {
				return refused[i].Ref < refused[j].Ref
			}

			return refused[i].UnixUser < refused[j].UnixUser
		})

		r := next(ctx, h, discovered, kept)
		r.Warnings = append(r.Warnings, refused...)
		r.Refused = len(refused)

		return r
	}
}

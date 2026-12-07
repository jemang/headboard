package api

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/alerts"
	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/notify"
	"github.com/jemang/headboard/internal/store"
)

// Every notification route acts on the signed-in account's own rows: there is
// no account id anywhere in a path or body. Reading and marking read need no
// sudo and write no audit entry; changing e-mail preferences does both.
// Only owners and admins get notifications (manage:keys), so every route is
// refused to anyone else with 403, as other admin-only routes are.

type notificationListOutput struct {
	Body struct {
		Notifications []store.UserNotification `json:"notifications"`
		// Next is the cursor for the following page; absent on the last.
		Next int64 `json:"next,omitempty"`
	}
}

type unreadOutput struct {
	Body struct {
		Unread   int `json:"unread"`
		Critical int `json:"critical"`
	}
}

type notifyPrefs struct {
	// Email is where notification e-mail goes; empty means the sign-in
	// address.
	Email     string `json:"email" maxLength:"254"`
	Critical  bool   `json:"critical"`
	Important bool   `json:"important"`
	Info      bool   `json:"info"`
	// Kinds sets or clears per-kind e-mail choices. Kinds not listed keep
	// their current choice; leaving the field out changes none.
	Kinds []kindChoice `json:"kinds,omitempty" maxItems:"64"`
}

// kindChoice is one kind's e-mail choice. Default true clears it, so the
// severity switch decides again; otherwise Email is mailed or not.
type kindChoice struct {
	Kind    string `json:"kind" maxLength:"64"`
	Email   bool   `json:"email,omitempty"`
	Default bool   `json:"default,omitempty"`
}

// kindPrefs is one kind as the Account page shows it: what it is, and
// whether this account gets it by e-mail.
type kindPrefs struct {
	alerts.KindInfo
	// Email is the effective choice: the account's own for this kind, else
	// its switch for the kind's severity.
	Email bool `json:"email"`
	// Overridden is true when the account chose for this kind itself.
	Overridden bool `json:"overridden"`
}

type notifyPrefsView struct {
	Email     string      `json:"email"`
	Critical  bool        `json:"critical"`
	Important bool        `json:"important"`
	Info      bool        `json:"info"`
	Kinds     []kindPrefs `json:"kinds"`
}

// prefsAudit is what the audit log records of the e-mail settings.
type prefsAudit struct {
	Email     string          `json:"email"`
	Critical  bool            `json:"critical"`
	Important bool            `json:"important"`
	Info      bool            `json:"info"`
	Kinds     map[string]bool `json:"kinds,omitempty"`
}

func auditOf(u store.User, kinds map[string]bool) prefsAudit {
	if len(kinds) == 0 {
		kinds = nil
	}

	return prefsAudit{Email: u.NotifyEmail, Critical: u.EmailCritical, Important: u.EmailImportant, Info: u.EmailInfo, Kinds: kinds}
}

func prefsView(u store.User, overrides map[string]bool) notifyPrefsView {
	v := notifyPrefsView{Email: u.NotifyEmail, Critical: u.EmailCritical, Important: u.EmailImportant, Info: u.EmailInfo}
	for _, k := range alerts.Kinds() {
		choice, ok := overrides[k.Kind]
		var own *bool
		if ok {
			own = &choice
		}
		v.Kinds = append(v.Kinds, kindPrefs{KindInfo: k, Email: notify.WantsKind(u, k.Severity, own), Overridden: ok})
	}

	return v
}

// kindChanges checks the per-kind choices and splits them into kinds to set
// and kinds to clear. An unknown or repeated kind is refused.
func kindChanges(in []kindChoice) (map[string]bool, []string, error) {
	set := map[string]bool{}
	var clear []string
	seen := map[string]bool{}
	for _, c := range in {
		if _, ok := alerts.LookupKind(c.Kind); !ok {
			return nil, nil, huma.Error422UnprocessableEntity(fmt.Sprintf("%q is not a notification kind", c.Kind))
		}
		if seen[c.Kind] {
			return nil, nil, huma.Error422UnprocessableEntity(fmt.Sprintf("%q is listed twice", c.Kind))
		}
		seen[c.Kind] = true
		if c.Default {
			clear = append(clear, c.Kind)
		} else {
			set[c.Kind] = c.Email
		}
	}

	return set, clear, nil
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "listNotifications",
			Method:      http.MethodGet,
			Path:        "/api/notifications",
			Summary:     "Your notifications, newest first",
			Tags:        []string{"notifications"},
		}, func(ctx context.Context, in *struct {
			Unread   bool   `query:"unread"`
			Severity string `query:"severity" enum:"critical,important,info,"`
			Before   int64  `query:"before" minimum:"0"`
			Limit    int    `query:"limit" minimum:"0" maximum:"200"`
		},
		) (*notificationListOutput, error) {
			p, err := require(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			limit := in.Limit
			if limit == 0 {
				limit = 50
			}

			list, err := deps.Store.ListNotifications(ctx, p.User.ID, store.NotificationFilter{
				Unread: in.Unread, Severity: in.Severity, Before: in.Before, Limit: limit + 1,
			})
			if err != nil {
				return nil, statusFor(err, "could not list notifications")
			}

			out := &notificationListOutput{}
			if len(list) > limit {
				list = list[:limit]
				out.Body.Next = list[len(list)-1].ID
			}
			out.Body.Notifications = list

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "unreadNotifications",
			Method:      http.MethodGet,
			Path:        "/api/notifications/unread",
			Summary:     "How many of your notifications are unread",
			Tags:        []string{"notifications"},
		}, func(ctx context.Context, _ *struct{}) (*unreadOutput, error) {
			p, err := require(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			total, critical, err := deps.Store.UnreadNotifications(ctx, p.User.ID)
			if err != nil {
				return nil, statusFor(err, "could not count notifications")
			}

			out := &unreadOutput{}
			out.Body.Unread, out.Body.Critical = total, critical

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "readNotification",
			Method:      http.MethodPost,
			Path:        "/api/notifications/{id}/read",
			Summary:     "Mark one of your notifications read",
			Tags:        []string{"notifications"},
		}, func(ctx context.Context, in *struct {
			ID int64 `path:"id"`
		},
		) (*unreadOutput, error) {
			p, err := require(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			ok, err := deps.Store.MarkNotificationRead(ctx, p.User.ID, in.ID, time.Now())
			if err != nil {
				return nil, statusFor(err, "could not mark the notification read")
			}
			if !ok {
				return nil, huma.Error404NotFound("no such notification")
			}

			return unreadFor(ctx, deps, p)
		})

		huma.Register(api, huma.Operation{
			OperationID: "readAllNotifications",
			Method:      http.MethodPost,
			Path:        "/api/notifications/read-all",
			Summary:     "Mark all your notifications read",
			Tags:        []string{"notifications"},
		}, func(ctx context.Context, _ *struct{}) (*unreadOutput, error) {
			p, err := require(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			if _, err := deps.Store.MarkAllNotificationsRead(ctx, p.User.ID, time.Now()); err != nil {
				return nil, statusFor(err, "could not mark notifications read")
			}

			return unreadFor(ctx, deps, p)
		})

		huma.Register(api, huma.Operation{
			OperationID: "getMyNotificationPrefs",
			Method:      http.MethodGet,
			Path:        "/api/me/notifications",
			Summary:     "Your own notification e-mail settings, per severity and per kind",
			Description: "Every notification kind with its label, usual severity, whether you get it " +
				"by e-mail, and whether that is your own choice for the kind or your severity switch.",
			Tags: []string{"notifications"},
		}, func(ctx context.Context, _ *struct{}) (*struct{ Body notifyPrefsView }, error) {
			p, err := require(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			overrides, err := deps.Store.KindEmailOverrides(ctx, p.User.ID)
			if err != nil {
				return nil, statusFor(err, "could not read your notification settings")
			}

			return &struct{ Body notifyPrefsView }{Body: prefsView(p.User, overrides)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "setMyNotificationPrefs",
			Method:      http.MethodPut,
			Path:        "/api/me/notifications",
			Summary:     "Your own notification e-mail settings",
			Description: "Which severities you also get by e-mail, and at which address, and per-kind " +
				"choices that override a severity switch for one kind. In-app notifications are always on. " +
				"It changes only the signed-in account.",
			Tags: []string{"notifications"},
		}, func(ctx context.Context, in *struct{ Body notifyPrefs }) (*struct{ Body MeBody }, error) {
			// Turning critical e-mail off can hide an outage, so it is a
			// sudo action like a password change.
			p, err := requireSudo(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}

			email := strings.TrimSpace(in.Body.Email)
			if email != "" && !notify.Deliverable(email) {
				return nil, huma.Error422UnprocessableEntity(
					"that is not an address that can receive mail: give one plain address such as ops@example.com")
			}

			set, clear, err := kindChanges(in.Body.Kinds)
			if err != nil {
				return nil, err
			}

			overrides, err := deps.Store.KindEmailOverrides(ctx, p.User.ID)
			if err != nil {
				return nil, statusFor(err, "could not read your notification settings")
			}
			before := auditOf(p.User, maps.Clone(overrides))

			u, err := deps.Store.SetNotifyPrefs(ctx, p.User.ID, store.NotifyPrefs{
				Email: email, Critical: in.Body.Critical, Important: in.Body.Important, Info: in.Body.Info,
			})
			if err != nil {
				return nil, statusFor(err, "could not save your notification settings")
			}
			if len(set) > 0 || len(clear) > 0 {
				if err := deps.Store.SetKindEmailOverrides(ctx, p.User.ID, set, clear); err != nil {
					return nil, statusFor(err, "could not save your notification settings")
				}
				maps.Copy(overrides, set)
				for _, k := range clear {
					delete(overrides, k)
				}
			}
			if after := auditOf(u, overrides); !reflect.DeepEqual(after, before) {
				finish(ctx, deps, p, "account.notify_prefs", "account", u.ID, u.Email, before, after)
			}

			p.User = u

			return &struct{ Body MeBody }{Body: meBodyFor(p)}, nil
		})
	})
}

func unreadFor(ctx context.Context, deps Deps, p auth.Principal) (*unreadOutput, error) {
	total, critical, err := deps.Store.UnreadNotifications(ctx, p.User.ID)
	if err != nil {
		return nil, statusFor(err, "could not count notifications")
	}

	if deps.Notify != nil {
		// other tabs of the same admin refresh their badge
		deps.Notify.Changed()
	}

	out := &unreadOutput{}
	out.Body.Unread, out.Body.Critical = total, critical

	return out, nil
}

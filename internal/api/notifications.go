package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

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
}

func prefsOf(u store.User) notifyPrefs {
	return notifyPrefs{Email: u.NotifyEmail, Critical: u.EmailCritical, Important: u.EmailImportant, Info: u.EmailInfo}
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
			OperationID: "setMyNotificationPrefs",
			Method:      http.MethodPut,
			Path:        "/api/me/notifications",
			Summary:     "Your own notification e-mail settings",
			Description: "Which severities you also get by e-mail, and at which address. In-app " +
				"notifications are always on. It changes only the signed-in account.",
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

			before := prefsOf(p.User)
			u, err := deps.Store.SetNotifyPrefs(ctx, p.User.ID, store.NotifyPrefs{
				Email: email, Critical: in.Body.Critical, Important: in.Body.Important, Info: in.Body.Info,
			})
			if err != nil {
				return nil, statusFor(err, "could not save your notification settings")
			}
			if after := prefsOf(u); after != before {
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

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/notify"
)

type keyReminderStatusOutput struct {
	Body struct {
		// Enabled is true when SMTP is configured for notification e-mail,
		// which carries the API key expiry reminders.
		Enabled bool `json:"enabled"`
		// Recipients is how many admins get notification e-mail now: active
		// owners and admins with critical or important e-mail on and a
		// deliverable address. Zero means no reminder is mailed.
		Recipients int `json:"recipients"`
	}
}

type keyReminderTestOutput struct {
	Body struct {
		Recipients int `json:"recipients"`
	}
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "getKeyReminder",
			Method:      http.MethodGet,
			Path:        "/api/key-reminders",
			Summary:     "Whether notification e-mail is configured, and for how many admins",
			Tags:        []string{"keys"},
		}, func(ctx context.Context, _ *struct{}) (*keyReminderStatusOutput, error) {
			if _, err := require(ctx, auth.CapManageKeys); err != nil {
				return nil, err
			}
			out := &keyReminderStatusOutput{}
			out.Body.Enabled = deps.KeyReminder != nil
			if deps.KeyReminder != nil {
				n, err := deps.KeyReminder.Recipients(ctx)
				if err != nil {
					return nil, statusFor(err, "could not count the reminder recipients")
				}
				out.Body.Recipients = n
			}

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "testKeyReminder",
			Method:      http.MethodPost,
			Path:        "/api/key-reminders/test",
			Summary:     "Send a test notification e-mail",
			Description: "Sends one test message to each admin who gets notification e-mail. It creates no notification and contains no key data.",
			Tags:        []string{"keys"},
		}, func(ctx context.Context, _ *struct{}) (*keyReminderTestOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageKeys)
			if err != nil {
				return nil, err
			}
			if deps.KeyReminder == nil {
				return nil, huma.Error409Conflict("e-mail reminders are not configured: set HEADBOARD_SMTP_HOST and HEADBOARD_SMTP_FROM")
			}

			n, err := deps.KeyReminder.SendTest(ctx)
			if errors.Is(err, notify.ErrNoRecipients) {
				return nil, huma.Error409Conflict("no recipients: every admin has turned notification e-mail off or has no deliverable address")
			}
			if err != nil {
				deps.Log.Warn("test reminder e-mail failed", "err", err)

				return nil, huma.Error502BadGateway("Could not send the test e-mail. The mail server refused it or could not be reached; Headboard's log has the reason.")
			}

			finish(ctx, deps, p, "apikey.reminder_test", "apikey", 0, "", nil, map[string]int{"recipients": n})

			out := &keyReminderTestOutput{}
			out.Body.Recipients = n

			return out, nil
		})
	})
}

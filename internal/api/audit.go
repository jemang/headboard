package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/store"
)

// auditCategories groups action families the way the activity page filters
// them. A category can span families: keys covers both kinds of key.
var auditCategories = map[string][]string{
	"devices":  {"device.", "registration."},
	"policy":   {"policy."},
	"people":   {"account.", "user."},
	"keys":     {"apikey.", "preauthkey."},
	"ssh":      {"ssh_"},
	"signin":   {"auth.", "sudo.", "passkey."},
	"settings": {"setting."},
}

type auditInput struct {
	Category string `query:"category" doc:"devices, policy, people, keys, ssh, signin or settings; empty for everything"`
	Actor    string `query:"actor" doc:"exact actor label: an email, cli or agent:<name>"`
	Search   string `query:"q" maxLength:"100" doc:"text contained in the actor, action, target or address"`
	Before   int64  `query:"before" doc:"cursor from the previous page's next"`
	Limit    int    `query:"limit" doc:"page size, at most 200" default:"50"`
}

type auditDailyInput struct {
	Days int `query:"days" minimum:"1" maximum:"90" default:"14" doc:"how many days back, today included"`
	// Minutes east of UTC, so days are the reader's days. The browser sends
	// -new Date().getTimezoneOffset().
	Offset int `query:"offset" minimum:"-840" maximum:"840" default:"0" doc:"the reader's minutes east of UTC"`
}

type auditDailyOutput struct {
	Body struct {
		Days []store.AuditDay `json:"days"`
	}
}

type auditOutput struct {
	Body struct {
		Entries []store.AuditEntry `json:"entries"`
		// Next is the cursor for the following page, 0 when this is the last.
		Next int64 `json:"next"`
	}
}

func init() {
	register(func(api huma.API, deps Deps) {
		huma.Register(api, huma.Operation{
			OperationID: "auditDaily",
			Method:      http.MethodGet,
			Path:        "/api/audit/daily",
			Summary:     "Changes, sign-ins and failed sign-ins per day",
			Description: "Counts only, for the dashboard chart: no names, addresses or record contents.",
			Tags:        []string{"audit"},
		}, func(ctx context.Context, in *auditDailyInput) (*auditDailyOutput, error) {
			if _, err := require(ctx, auth.CapViewAudit); err != nil {
				return nil, err
			}

			days := in.Days
			if days <= 0 {
				days = 14
			}

			// From the reader's midnight, days-1 days ago.
			local := time.Now().UTC().Add(time.Duration(in.Offset) * time.Minute)
			start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC).
				AddDate(0, 0, -(days - 1)).Add(-time.Duration(in.Offset) * time.Minute)

			list, err := deps.Store.AuditDaily(ctx, start, in.Offset)
			if err != nil {
				return nil, statusFor(err, "could not count the audit log")
			}

			out := &auditDailyOutput{}
			out.Body.Days = list

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "listAudit",
			Method:      http.MethodGet,
			Path:        "/api/audit",
			Summary:     "Who changed what, newest first",
			Tags:        []string{"audit"},
		}, func(ctx context.Context, in *auditInput) (*auditOutput, error) {
			p, err := require(ctx, auth.CapViewAudit)
			if err != nil {
				return nil, err
			}

			prefixes, ok := auditCategories[in.Category]
			if in.Category != "" && !ok {
				return nil, huma.Error422UnprocessableEntity("unknown category " + in.Category)
			}

			limit := in.Limit
			if limit <= 0 || limit > 200 {
				limit = 50
			}

			// One extra row says whether another page exists without a count query.
			entries, err := deps.Store.ListAudit(ctx, store.AuditFilter{
				Prefixes: prefixes, Actor: in.Actor, Search: strings.TrimSpace(in.Search),
				// Their address is masked below for this caller, so it must
				// not be findable either.
				MaskFailedSignIns: !p.Can(auth.CapManageUsers),
				Before:            in.Before, Limit: limit + 1,
			})
			if err != nil {
				return nil, statusFor(err, "could not read the audit log")
			}

			if !p.Can(auth.CapManageUsers) {
				for i := range entries {
					if entries[i].Action == "auth.login_failed" {
						entries[i].ActorLabel = maskEmail(entries[i].ActorLabel)
					}
				}
			}

			out := &auditOutput{}
			if len(entries) > limit {
				entries = entries[:limit]
				out.Body.Next = entries[limit-1].ID
			}
			out.Body.Entries = entries
			if out.Body.Entries == nil {
				out.Body.Entries = []store.AuditEntry{}
			}

			return out, nil
		})
	})
}

// maskEmail keeps the first letter and the domain of an attempted sign-in
// email. Anything that is not an email (a password typed into the wrong box)
// is hidden whole.
func maskEmail(s string) string {
	if s == "" {
		return ""
	}

	at := strings.LastIndex(s, "@")
	if at < 1 {
		return "***"
	}

	return s[:1] + "***" + s[at:]
}

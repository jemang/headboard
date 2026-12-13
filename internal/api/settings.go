package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/settings"
)

// SettingView is one owner-editable setting as the Settings page shows it.
type SettingView struct {
	Key  string `json:"key"`
	Kind string `json:"kind" enum:"bool,choice,duration,url"`
	// Value is what Headboard uses now.
	Value   string   `json:"value"`
	Default string   `json:"default"`
	Choices []string `json:"choices,omitempty"`
	// Min and Max bound a duration, written like 15m or 720h.
	Min string `json:"min,omitempty"`
	Max string `json:"max,omitempty"`
	// Source is where Value came from. environment means the variable named
	// by Env sets it, and the page shows it read-only.
	Source string `json:"source" enum:"environment,saved,default"`
	Env    string `json:"env"`
	// Problem explains an environment or saved value that is ignored.
	Problem   string     `json:"problem,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	// Unavailable is why the setting cannot take effect whatever its value
	// (passkeys on a public URL that cannot carry them).
	Unavailable string `json:"unavailable,omitempty"`
}

type settingsOutput struct {
	Body struct {
		Settings []SettingView `json:"settings"`
	}
}

type settingKeyInput struct {
	Key string `path:"key"`
}

type settingPutInput struct {
	Key  string `path:"key"`
	Body struct {
		Value string `json:"value" doc:"The new value: on/off, a choice, a duration such as 12h, or a URL (empty turns it off)."`
	}
}

type settingOutput struct {
	Body SettingView
}

func init() {
	register(func(api huma.API, deps Deps) {
		if deps.Settings == nil {
			return
		}

		huma.Register(api, huma.Operation{
			OperationID: "listSettings",
			Method:      http.MethodGet,
			Path:        "/api/settings",
			Summary:     "Owner-editable settings, with where each value comes from",
			Tags:        []string{"settings"},
		}, func(ctx context.Context, _ *struct{}) (*settingsOutput, error) {
			if _, err := require(ctx, auth.CapManageSettings); err != nil {
				return nil, err
			}

			out := &settingsOutput{}
			for _, v := range deps.Settings.List() {
				out.Body.Settings = append(out.Body.Settings, settingView(deps, v))
			}

			return out, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "updateSetting",
			Method:      http.MethodPut,
			Path:        "/api/settings/{key}",
			Summary:     "Save a setting",
			Description: "Refused with 409 when an environment variable sets it. Needs the PIN.",
			Tags:        []string{"settings"},
		}, func(ctx context.Context, in *settingPutInput) (*settingOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageSettings)
			if err != nil {
				return nil, err
			}

			key := settings.Key(in.Key)
			before := deps.Settings.View(key)

			// The debug key goes with every request to this URL, so a URL
			// saved here may only point at the Headscale host.
			if key == settings.HeadscaleDebugURL && strings.TrimSpace(in.Body.Value) != "" {
				if host := settings.Host(deps.HeadscaleURL); !settings.SameHost(in.Body.Value, host) {
					return nil, huma.Error422UnprocessableEntity(fmt.Sprintf("must be on the Headscale host (%s), such as http://%s:9090", host, host))
				}
			}

			after, err := deps.Settings.Set(ctx, key, in.Body.Value)
			if err != nil {
				return nil, settingError(err)
			}

			audit(ctx, deps, p, "setting.update", "setting", 0, in.Key, auditSetting(before), auditSetting(after))

			return &settingOutput{Body: settingView(deps, after)}, nil
		})

		huma.Register(api, huma.Operation{
			OperationID: "resetSetting",
			Method:      http.MethodDelete,
			Path:        "/api/settings/{key}",
			Summary:     "Put a setting back to its default",
			Tags:        []string{"settings"},
		}, func(ctx context.Context, in *settingKeyInput) (*settingOutput, error) {
			p, err := requireSudo(ctx, auth.CapManageSettings)
			if err != nil {
				return nil, err
			}

			key := settings.Key(in.Key)
			before := deps.Settings.View(key)

			after, err := deps.Settings.Reset(ctx, key)
			if err != nil {
				return nil, settingError(err)
			}

			audit(ctx, deps, p, "setting.reset", "setting", 0, in.Key, auditSetting(before), auditSetting(after))

			return &settingOutput{Body: settingView(deps, after)}, nil
		})
	})
}

func settingView(deps Deps, v settings.View) SettingView {
	out := SettingView{
		Key:       string(v.Key),
		Kind:      string(v.Kind),
		Value:     v.Value,
		Default:   v.Default,
		Choices:   v.Choices,
		Source:    string(v.Source),
		Env:       v.Env,
		Problem:   v.Problem,
		UpdatedAt: v.UpdatedAt,
	}

	if v.Kind == settings.KindDuration {
		out.Min, out.Max = settings.FormatDuration(v.Min), settings.FormatDuration(v.Max)
	}

	if v.Key == settings.Passkeys {
		out.Unavailable = deps.PasskeysUnavailable
	}

	return out
}

// auditSetting is the before/after the audit log keeps: the value and where it
// came from, nothing else.
func auditSetting(v settings.View) map[string]string {
	return map[string]string{"value": v.Value, "source": string(v.Source)}
}

func settingError(err error) error {
	switch {
	case errors.Is(err, settings.ErrUnknown):
		return huma.Error404NotFound("no such setting")
	case errors.Is(err, settings.ErrLocked):
		return huma.Error409Conflict("an environment variable sets this; change it there and restart Headboard")
	}

	var se *settings.StoreError
	if errors.As(err, &se) {
		return huma.NewError(http.StatusInternalServerError, "could not save the setting", err)
	}

	return huma.Error422UnprocessableEntity(err.Error())
}

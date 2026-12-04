package api

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/auth"
	"github.com/jemang/headboard/internal/hs"
	"github.com/jemang/headboard/internal/store"
)

func TestRegistrationInfoRequiresDeviceManagement(t *testing.T) {
	deps := Deps{HeadscalePublicURL: "https://hs.example"}
	owner := auth.Principal{User: store.User{Role: store.RoleOwner, Admission: store.AdmissionActive, PinHash: "set"}}

	info, err := registrationInfo(auth.WithPrincipal(t.Context(), owner), deps)
	if err != nil {
		t.Fatalf("owner registration info: %v", err)
	}
	if info.HeadscalePublicURL != "https://hs.example" {
		t.Errorf("headscale public URL = %q, want %q", info.HeadscalePublicURL, "https://hs.example")
	}

	member := auth.Principal{User: store.User{Role: store.RoleMember, Admission: store.AdmissionActive}}
	info, err = registrationInfo(auth.WithPrincipal(t.Context(), member), deps)
	if err != nil {
		t.Fatalf("member registration info: %v", err)
	}
	if info.HeadscalePublicURL != "https://hs.example" {
		t.Errorf("member public URL = %q, want %q", info.HeadscalePublicURL, "https://hs.example")
	}

	pending := auth.Principal{User: store.User{Role: store.RoleMember, Admission: store.AdmissionPending}}
	if _, err := registrationInfo(auth.WithPrincipal(t.Context(), pending), deps); err == nil {
		t.Error("pending account received registration info")
	}
}

// Retest 3 item 34: approving an id that was already used showed Headscale's
// raw "registration not found".
func TestUnknownRegistrationIsAPlainSentence(t *testing.T) {
	for _, upstreamErr := range []error{
		&hs.APIError{Status: http.StatusNotFound, Body: `{"code":5,"message":"registration not found"}`},
		&hs.APIError{Status: http.StatusInternalServerError, Body: `{"code":13,"message":"registration not found"}`},
	} {
		for _, c := range []struct{ msg, want string }{
			{"could not approve the registration", notPendingApprove},
			{"could not reject the registration", notPendingReject},
		} {
			err := registrationUpstream(upstreamErr, c.msg, c.want)
			status, ok := err.(huma.StatusError)
			if !ok || status.GetStatus() != http.StatusNotFound || status.Error() != c.want {
				t.Errorf("%v → %v", upstreamErr, err)
			}
		}
	}
	if !strings.HasPrefix(notPendingApprove, "That registration is no longer pending.") {
		t.Error(notPendingApprove)
	}

	// Anything else keeps the general handling.
	err := registrationUpstream(errors.New("connection refused"), "could not approve the registration", notPendingApprove)
	if s, _ := err.(huma.StatusError); s == nil || s.GetStatus() != http.StatusBadGateway {
		t.Errorf("transport error = %v", err)
	}
}

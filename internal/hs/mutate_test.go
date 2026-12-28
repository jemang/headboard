package hs

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Headscale deletes a pre-auth key by id, given as a query parameter.
func TestDeletePreAuthKeyAsksHeadscaleByID(t *testing.T) {
	var method, path, id, authorization string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, id, authorization = r.Method, r.URL.Path, r.URL.Query().Get("id"), r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	if err := New(srv.URL, "test-key", 5*time.Second).DeletePreAuthKey(t.Context(), "7"); err != nil {
		t.Fatal(err)
	}

	if method != http.MethodDelete || path != "/api/v1/preauthkey" || id != "7" {
		t.Errorf("request = %s %s id=%q, want DELETE /api/v1/preauthkey id=7", method, path, id)
	}
	if authorization != "Bearer test-key" {
		t.Errorf("authorization = %q, want the API key as a bearer token", authorization)
	}
}

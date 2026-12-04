package api

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jemang/headboard/internal/hs"
)

// errorLog receives the causes that serverErrors keeps out of responses.
// Mount sets it; until then (and in tests that never mount) slog.Default is
// used.
var errorLog atomic.Pointer[slog.Logger]

// humaNewError is Huma's own constructor, kept so serverErrors can delegate.
var humaNewError = huma.NewError

func init() {
	huma.NewError = serverErrors
}

// serverErrors builds Huma's error responses with one rule added: a 5xx
// response never carries its causes.
//
// A cause on a 5xx is almost always an upstream failure (Headscale, SMTP, the
// database), and its text names internal hosts, ports and paths, for example
// "Get \"http://10.0.0.5:8080/api/v1/node\": dial tcp …". The browser gets only
// the handler's sentence; the cause goes to the server log, where an operator
// can read it. 4xx causes are kept: they are Huma's validation details and the
// reasons a person can act on.
func serverErrors(status int, msg string, errs ...error) huma.StatusError {
	if len(errs) == 0 {
		return humaNewError(status, msg)
	}

	log := errorLog.Load()
	if log == nil {
		log = slog.Default()
	}

	if status >= http.StatusInternalServerError {
		log.Warn(msg, causes(status, errs)...)

		return humaNewError(status, msg)
	}

	// A 4xx can still wrap an upstream failure, such as a policy check
	// that never reached Headscale. A transport error is dropped like a
	// 5xx cause; a Headscale refusal keeps only its reason.
	kept := make([]error, 0, len(errs))
	for _, err := range errs {
		switch {
		case err == nil:
		case isTransport(err):
			log.Warn(msg, causes(status, []error{err})...)
		default:
			var apiErr *hs.APIError
			if errors.As(err, &apiErr) {
				if reason := upstreamDetail(apiErr.Body, ""); reason != "" {
					kept = append(kept, errors.New(reason))
				}

				continue
			}

			kept = append(kept, err)
		}
	}

	return humaNewError(status, msg, kept...)
}

// isTransport reports an error from reaching a server at all. Its text names
// the address that was dialled.
func isTransport(err error) bool {
	var urlErr *url.Error

	var netErr net.Error

	return errors.As(err, &urlErr) || errors.As(err, &netErr)
}

func causes(status int, errs []error) []any {
	args := []any{"status", status}
	for _, err := range errs {
		if err != nil {
			args = append(args, "err", err)
		}
	}

	return args
}

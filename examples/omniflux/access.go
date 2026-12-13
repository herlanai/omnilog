// Package fluxlog demonstrates an OmniFlux adapter without coupling the
// logger to any particular framework or HTTP middleware stack.
package fluxlog

import (
	"context"
	"io"
	"net/http"
	"slices"

	flux "github.com/herlanai/omniflux"
	"github.com/herlanai/omnilog"
)

// New resolves traces even after standard context wrappers hide TraceID().
func New(w io.Writer, opts ...omnilog.Option) *omnilog.Logger {
	return omnilog.New(w, append(opts, omnilog.TraceSource(flux.TraceID))...)
}

// Access observes completed requests. Place it outside flux.Recover.
func Access(log *omnilog.Logger, skipPaths ...string) flux.Layer {
	observe := flux.Observe(func(_ context.Context, a flux.Access) {
		log.Access(omnilog.Access(a))
	})
	if len(skipPaths) == 0 {
		return observe
	}
	skip := slices.Clone(skipPaths)
	return func(next http.Handler) http.Handler {
		logged := observe(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if slices.Contains(skip, r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			logged.ServeHTTP(w, r)
		})
	}
}

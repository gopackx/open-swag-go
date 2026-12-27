// Package redirect builds the /docs -> /docs/ redirect shared by the adapters.
package redirect

import (
	"net/url"
	"strings"
)

// WithSlash returns the Location that adds a trailing slash to the requested
// path. Using the request rather than the mount path keeps router prefixes,
// and the query string is kept because DocsAuth reads ?key= from it.
//
// The path is client-controlled when the prefix has parameters, so it is
// emitted escaped and with a single leading slash: "//host/docs" or
// "/\host/docs" would otherwise send the browser to another host.
func WithSlash(u *url.URL) string {
	to := "/" + strings.TrimLeft(u.EscapedPath(), "/")
	if !strings.HasSuffix(to, "/") {
		to += "/"
	}
	if u.RawQuery != "" {
		to += "?" + u.RawQuery
	}
	return to
}

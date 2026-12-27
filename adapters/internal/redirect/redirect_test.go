package redirect

import (
	"net/url"
	"testing"
)

func TestWithSlash(t *testing.T) {
	for _, c := range []struct {
		u    url.URL
		want string
	}{
		{url.URL{Path: "/docs"}, "/docs/"},
		{url.URL{Path: "/docs/"}, "/docs/"},
		{url.URL{Path: "/"}, "/"},
		{url.URL{Path: "/api/docs", RawQuery: "key=a%26b"}, "/api/docs/?key=a%26b"},
		{url.URL{Path: "//evil.example/docs"}, "/evil.example/docs/"},
		{url.URL{Path: "///evil.example"}, "/evil.example/"},
		{url.URL{Path: `/\evil.example/docs`}, "/%5Cevil.example/docs/"},
		{url.URL{Path: `/\evil.example/docs`, RawPath: `/\evil.example/docs`}, "/%5Cevil.example/docs/"},
		{url.URL{Path: "/a?b/docs"}, "/a%3Fb/docs/"},
	} {
		if got := WithSlash(&c.u); got != c.want {
			t.Errorf("WithSlash(%+v) = %q, want %q", c.u, got, c.want)
		}
	}
}

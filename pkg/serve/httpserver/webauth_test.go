// Copyright ©️ Ant Group. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package httpserver

import (
	"crypto/tls"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestResolveScheme(t *testing.T) {
	cases := []struct {
		name    string
		tls     bool
		headers map[string]string
		want    string
	}{
		{name: "plain HTTP", want: "http"},
		{name: "direct TLS", tls: true, want: "https"},
		{name: "forwarded https", headers: map[string]string{"X-Forwarded-Proto": "https"}, want: "https"},
		{name: "forwarded case", headers: map[string]string{"X-Forwarded-Proto": "HTTPS"}, want: "HTTPS"},
		{name: "chained proxies", headers: map[string]string{"X-Forwarded-Proto": "https,http"}, want: "https"},
		{name: "real scheme", headers: map[string]string{"X-Real-Scheme": "https"}, want: "https"},
		{name: "client scheme", headers: map[string]string{"X-Client-Scheme": "https"}, want: "https"},
		{name: "forwarded http", headers: map[string]string{"X-Forwarded-Proto": "http"}, want: "http"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			if got := resolveScheme(r); got != tc.want {
				t.Errorf("resolveScheme = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSecureRequest(t *testing.T) {
	r := httptest.NewRequest("POST", "/login", nil)
	if secureRequest(r) {
		t.Error("a plain HTTP request was treated as secure")
	}
	r.Header.Set("X-Forwarded-Proto", "https,http")
	if !secureRequest(r) {
		t.Error("a forwarded HTTPS request was not treated as secure")
	}
}

func TestRedirectAfterLogin(t *testing.T) {
	cases := []struct{ in, want string }{
		{"/", "/"},
		{"/repos/demo?tab=1", "/repos/demo?tab=1"},
		{"/login?return=//evil.example", "/login?return=//evil.example"},
		{"", "/"},
		{"evil.example", "/"},
		{"//evil.example", "/"},
		{"///evil.example", "/"},
		{`/\evil.example`, "/"},
		{`\evil.example`, "/evil.example"},
		{"https://evil.example", "/"},
		{"http://evil.example/x", "/"},
		{"http:/evil.example", "/"},
		{"javascript:alert(1)", "/"},
	}
	for _, tc := range cases {
		r := httptest.NewRequest("POST", "/login?return="+url.QueryEscape(tc.in), nil)
		w := httptest.NewRecorder()
		redirectAfterLogin(w, r)
		if got := w.Header().Get("Location"); got != tc.want {
			t.Errorf("redirectAfterLogin(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

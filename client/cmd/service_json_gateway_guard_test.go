//go:build !ios && !android

package cmd

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuardTCPJSONGateway(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		origins []string
		want    int
	}{
		{name: "ipv4 loopback", host: "127.0.0.1:1234", want: http.StatusOK},
		{name: "ipv4 loopback range", host: "127.0.0.2:1234", want: http.StatusOK},
		{name: "ipv6 loopback", host: "[::1]:1234", want: http.StatusOK},
		{name: "localhost", host: "localhost:1234", want: http.StatusOK},
		{name: "localhost uppercase", host: "LocalHost:1234", want: http.StatusOK},
		{name: "localhost without port", host: "localhost", want: http.StatusOK},
		{name: "ipv4-mapped loopback", host: "[::ffff:127.0.0.1]:1234", want: http.StatusOK},
		{name: "dns rebinding host", host: "evil.example:1234", want: http.StatusForbidden},
		{name: "lan ip", host: "10.0.0.1:1234", want: http.StatusForbidden},
		{name: "wildcard ip", host: "0.0.0.0:1234", want: http.StatusForbidden},
		{name: "empty host", host: "", want: http.StatusForbidden},
		{name: "browser origin", host: "127.0.0.1:1234", origins: []string{"https://evil.example"}, want: http.StatusForbidden},
		{name: "null origin", host: "localhost:1234", origins: []string{"null"}, want: http.StatusForbidden},
		{name: "empty origin header", host: "localhost:1234", origins: []string{""}, want: http.StatusForbidden},
		{name: "same origin", host: "localhost:1234", origins: []string{"http://localhost:1234"}, want: http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			h := guardTCPJSONGateway(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				called = true
				w.WriteHeader(http.StatusOK)
			}))

			req := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
			req.Host = tt.host
			for _, o := range tt.origins {
				req.Header.Add("Origin", o)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
			if called != (tt.want == http.StatusOK) {
				t.Errorf("next handler called = %v, want %v", called, tt.want == http.StatusOK)
			}
		})
	}
}

func TestIsLoopbackHost(t *testing.T) {
	tests := map[string]bool{
		"127.0.0.1:8080":          true,
		"[::1]:8080":              true,
		"[::1]":                   true,
		"::1":                     true,
		"localhost":               true,
		"localhost:8080":          true,
		"[::ffff:127.0.0.1]:8080": true,
		"evil.example:8080":       false,
		"localhost.evil.example":  false,
		"10.0.0.1:8080":           false,
		"[::]:8080":               false,
		"":                        false,
	}
	for host, want := range tests {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

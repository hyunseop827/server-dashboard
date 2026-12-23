package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"server-dashboard/internal/status"
)

func get(host, path string) *httptest.ResponseRecorder {
	last := func() status.Status { return status.Status{Host: status.Host{Name: "debianserver"}} }
	r := httptest.NewRequest("GET", path, nil)
	r.Host = host
	w := httptest.NewRecorder()
	newHandler(last).ServeHTTP(w, r)
	return w
}

func TestPages(t *testing.T) {
	for path, want := range map[string]string{
		"/":          "<title>Home server</title>",
		"/app.js":    "refresh",
		"/style.css": ":root",
		"/icon.svg":  "<svg",
	} {
		if w := get("localhost:8080", path); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d, want %q in it", path, w.Code, want)
		}
	}

	var s status.Status
	if err := json.Unmarshal(get("127.0.0.1:8080", "/api/status").Body.Bytes(), &s); err != nil || s.Host.Name != "debianserver" {
		t.Errorf("cannot read the state: %v, %+v", err, s.Host)
	}
}

// Other names must be refused, so that other websites cannot read the page in secret.
func TestHost(t *testing.T) {
	for host, want := range map[string]int{
		"localhost:8080":      200,
		"localhost:9999":      200, // another port can be chosen for ssh -L
		"127.0.0.1:8080":      200,
		"localhost":           200,
		"evil.example:8080":   403,
		"localhost.evil.com":  403,
		"192.168.0.10:8080":   403,
		"":                    403,
		"localhost@evil.com":  403,
		"127.0.0.1.nip.io:80": 403,
	} {
		if w := get(host, "/api/status"); w.Code != want {
			t.Errorf("Host %q: %d, want %d", host, w.Code, want)
		}
	}
}

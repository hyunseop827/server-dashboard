package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"homeserver/internal/status"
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
		"/":          "<title>홈서버</title>",
		"/app.js":    "refresh",
		"/style.css": ":root",
		"/icon.svg":  "<svg",
	} {
		if w := get("localhost:8080", path); w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d, %q가 있어야 함", path, w.Code, want)
		}
	}

	var s status.Status
	if err := json.Unmarshal(get("127.0.0.1:8080", "/api/status").Body.Bytes(), &s); err != nil || s.Host.Name != "debianserver" {
		t.Errorf("상태를 읽을 수 없음: %v, %+v", err, s.Host)
	}
}

// 이름이 다르면 거절해야 한다. 다른 웹사이트가 몰래 읽는 것을 막기 위해서다.
func TestHost(t *testing.T) {
	for host, want := range map[string]int{
		"localhost:8080":      200,
		"localhost:9999":      200, // ssh -L에서 다른 포트를 골라도 된다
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
			t.Errorf("Host %q: %d, 기대한 것 %d", host, w.Code, want)
		}
	}
}

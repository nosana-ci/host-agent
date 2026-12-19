package podman

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInfoFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"unavailable", 503, "proxy token=private", "/info returned HTTP 503 Service Unavailable"},
		{"storage", 500, `{"message":"writing private: no space left on device"}`, "no space left"},
		{"invalid", 200, "private", "invalid"},
		{"empty version", 200, "{}", "version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(tc.status, tc.body)
			_, err := c.Info(t.Context())
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("got %v, want %q and no response body", err, tc.want)
			}
		})
	}
}

func TestInfoMissingSocket(t *testing.T) {
	_, err := New(t.TempDir() + "/missing").Info(t.Context())
	if err == nil || !strings.Contains(err.Error(), "socket") || strings.Contains(err.Error(), "http://d") {
		t.Fatalf("missing socket: %v", err)
	}
}

func TestPullFailures(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"service", 503, "private", "/images/pull returned HTTP 503"},
		{"stream", 200, `{"error":"reading https://registry.invalid/?token=private: 503 Service Unavailable"}`, "503 Service Unavailable"},
		{"nested", 500, `{"message":"reading manifest: received unexpected HTTP status: 503 Service Unavailable"}`, "503 Service Unavailable"},
		{"dns", 200, `{"error":"lookup private: no such host"}`, "DNS"},
		{"image tag", 200, `{"error":"reading example/app:503 failed"}`, "logs"},
		{"unknown", 200, `{"error":"private"}`, "logs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := testClient(tc.status, tc.body).Pull(t.Context(), "example/node:v1")
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") || !strings.Contains(err.Error(), "example/node:v1") {
				t.Fatalf("got %v, want image and %q without private details", err, tc.want)
			}
		})
	}
}

type responseFunc func(*http.Request) (*http.Response, error)

func (f responseFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testClient(code int, body string) *Client {
	return &Client{http: &http.Client{Transport: responseFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != apiPrefix+"/info" && r.URL.Path != apiPrefix+"/images/pull" {
			return nil, errors.New("unexpected path")
		}
		rec := httptest.NewRecorder()
		rec.WriteHeader(code)
		_, _ = rec.WriteString(body)
		return rec.Result(), nil
	})}}
}

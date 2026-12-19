package node

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestNodePullProblem(t *testing.T) {
	var info Info
	if err := json.Unmarshal([]byte(`{"history":[
		{"status":"pulling-image-failed","details":{"image":"example/image","error":"503 Service Unavailable ?token=private"},"at":"2026-01-01T01:00:00Z"},
		{"status":"pulling-image-success","details":{"image":"example/other"},"at":"2026-01-01T01:00:01Z"},
		{"status":"pulling-image-success","details":{"image":"example/image"},"at":"2026-01-01T01:00:02Z"}
	]}`), &info); err != nil {
		t.Fatal(err)
	}
	now := info.History[2].At
	s := &Supervisor{nodePull: info.lastPullFailure()}
	if got := s.PullProblem(now); got != "" {
		t.Fatalf("successful retry: %q", got)
	}
	info.History = info.History[:2]
	s.nodePull = info.lastPullFailure()
	if got := s.PullProblem(now); !strings.Contains(got, "503") || strings.Contains(got, "private") {
		t.Fatalf("reported failure: %q", got)
	}
	s.observe(t.Context(), nil, "")
	if got := s.PullProblem(now); !strings.Contains(got, "503") {
		t.Fatalf("lost the pull failure when Podman went down: %q", got)
	}
	if got := s.PullProblem(now.Add(time.Hour)); got != "" {
		t.Fatalf("stale failure: %q", got)
	}
}

func TestPullActivityOmitsPrivateResponse(t *testing.T) {
	info := Info{State: "DOWNLOADING_RESOURCES", Status: "pulling-image-failed", Details: map[string]any{"error": "request failed with status code 503 ?token=private"}}
	if got := info.Activity().Detail; !strings.Contains(got, "503") || strings.Contains(got, "private") {
		t.Fatalf("activity: %q", got)
	}
}

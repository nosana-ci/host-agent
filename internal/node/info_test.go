package node

import (
	"encoding/json"
	"testing"
	"time"
)

const infoJSON = `{
  "node": "Addr", "state": "QUEUED", "status": "queueing-in-market-position",
  "details": {"node": "Addr", "market": "7xMarket", "position": 3, "count": 12},
  "since": "2026-11-04T10:00:05Z",
  "history": [
    {"status": "waiting-for-sol", "details": {}, "at": "2026-11-04T10:00:00Z"},
    {"status": "sol-funded", "details": {"sol": 0.01}, "at": "2026-11-04T10:00:03Z"},
    {"status": "queueing-in-market-success", "details": {"market": "7xMarket"}, "at": "2026-11-04T10:00:04Z"},
    {"status": "queueing-in-market-position", "details": {"position": 3}, "at": "2026-11-04T10:00:05Z"}
  ]
}`

func TestActivityAndEventsFromNodeInfo(t *testing.T) {
	var info Info
	if err := json.Unmarshal([]byte(infoJSON), &info); err != nil {
		t.Fatal(err)
	}
	a := info.Activity()
	if a == nil || a.Kind != "queue" || a.Detail != "position 3 of 12 in market 7xMarket" || !a.Since.Equal(time.Date(2026, 11, 4, 10, 0, 5, 0, time.UTC)) {
		t.Fatalf("activity: %+v", a)
	}
	if info.Prompt() != "" {
		t.Fatal("no prompt while queued")
	}

	// The first read primes the watermark without reporting history as news.
	events, at := info.Events(time.Time{})
	if len(events) != 0 || !at.Equal(time.Date(2026, 11, 4, 10, 0, 5, 0, time.UTC)) {
		t.Fatalf("first read: %d events, watermark %s", len(events), at)
	}
	events, _ = info.Events(time.Date(2026, 11, 4, 10, 0, 2, 0, time.UTC))
	if len(events) != 2 || events[0].Message != "the node wallet holds enough SOL; the node goes on" || events[1].Message != "queued in market 7xMarket" || events[1].Level != "info" {
		t.Fatalf("events: %+v", events)
	}

	info.State, info.Status, info.Details = "RESTARTING", "node-restarting", map[string]any{"delay": "60", "at": "2026-11-04T10:01:05Z"}
	if a = info.Activity(); a == nil || a.Kind != "restart" || !a.Since.Equal(time.Date(2026, 11, 4, 10, 1, 5, 0, time.UTC)) {
		t.Fatalf("restart: %+v", a)
	}
	info.State = "WAITING_FOR_REGISTRATION"
	if info.Prompt() != "registration" || info.Activity() != nil {
		t.Fatalf("prompt %q, activity %+v", info.Prompt(), info.Activity())
	}
}

func TestActivityNamesThePhaseAndItsStep(t *testing.T) {
	var info Info
	if err := json.Unmarshal([]byte(`{
  "state": "BENCHMARKING", "status": "pulling-image",
  "details": {"image": "docker.io/ollama/ollama:0.32.6", "progress": {"desc": "Pulling", "total": 200, "current": 50}},
  "since": "2026-12-02T11:42:34Z",
  "history": [
    {"status": "benchmark-running", "details": {}, "at": "2026-12-02T11:37:37Z"},
    {"status": "pulling-image", "details": {}, "at": "2026-12-02T11:42:34Z"}
  ]}`), &info); err != nil {
		t.Fatal(err)
	}
	a := info.Activity()
	if a == nil || a.Kind != "benchmark" || a.Detail != "pulling ollama/ollama:0.32.6, 25%" || !a.Since.Equal(time.Date(2026, 12, 2, 11, 37, 37, 0, time.UTC)) {
		t.Fatalf("benchmark: %+v", a)
	}

	info.State, info.Status = "DOWNLOADING_RESOURCES", "running-container"
	info.Details = map[string]any{"image": "registry.hub.docker.com/nosana/resource-manager:v1.1.19"}
	info.History = append(info.History, struct {
		Status  string         `json:"status"`
		Details map[string]any `json:"details"`
		At      time.Time      `json:"at"`
	}{Status: "downloading-market-resources", At: time.Date(2026, 12, 2, 11, 50, 3, 0, time.UTC)})
	if a = info.Activity(); a == nil || a.Kind != "resources" || a.Detail != "starting nosana/resource-manager:v1.1.19" || !a.Since.Equal(time.Date(2026, 12, 2, 11, 50, 3, 0, time.UTC)) {
		t.Fatalf("resources: %+v", a)
	}

	info.State, info.Status = "BENCHMARKING", "running-container-success"
	info.Details = map[string]any{"image": "nosana/llm-benchmark:0.0.3", "name": "a08a-3"}
	if a = info.Activity(); a == nil || a.Detail != "running nosana/llm-benchmark:0.0.3" {
		t.Fatalf("running: %+v", a)
	}
	info.Status, info.Details = "stopping-container-success", map[string]any{}
	if a = info.Activity(); a == nil || a.Detail != "" {
		t.Fatalf("a step without a description shows none, not its status: %+v", a)
	}

	info.State, info.Status, info.Details = "HEALTHCHECK", "health-check-running", map[string]any{}
	if a = info.Activity(); a == nil || a.Kind != "healthcheck" || a.Detail != "" {
		t.Fatalf("health check: %+v", a)
	}
}

func TestOpened(t *testing.T) {
	var info Info
	if err := json.Unmarshal([]byte(`{"history":[{"status":"api-starting","at":"2026-11-25T14:40:21.801Z"},{"status":"api-started","at":"2026-11-25T14:40:27.000Z"}]}`), &info); err != nil {
		t.Fatal(err)
	}
	if !info.Opened(time.Date(2026, 11, 25, 14, 40, 20, 0, time.UTC)) {
		t.Fatal("api-started after the container started: the tunnel is open")
	}
	if info.Opened(time.Date(2026, 11, 25, 14, 50, 0, 0, time.UTC)) {
		t.Fatal("api-started of an earlier container counted for this one")
	}
}

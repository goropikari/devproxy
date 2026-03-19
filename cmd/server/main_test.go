package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/goropikari/devproxy/internal/config"
)

func TestSendJSONResponse_NormalizesNilTargets(t *testing.T) {
	t.Parallel()

	s := &Server{
		config: &config.Config{
			Apps: map[string]config.AppConfig{
				"web": {
					ListenPort:   30000,
					ActiveTarget: "",
					Targets:      nil,
				},
			},
		},
	}

	rr := httptest.NewRecorder()
	s.sendJSONResponse(rr)

	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status code: %d", rr.Code)
	}

	var resp struct {
		Config struct {
			Apps map[string]struct {
				Targets []config.Target `json:"targets"`
			} `json:"apps"`
		} `json:"config"`
		Error string `json:"error,omitempty"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	targets, ok := resp.Config.Apps["web"]
	if !ok {
		t.Fatalf("web app is missing in response")
	}
	if targets.Targets == nil {
		t.Fatalf("targets should be normalized to empty array, got nil")
	}
	if len(targets.Targets) != 0 {
		t.Fatalf("targets should be empty, got %d", len(targets.Targets))
	}
}

func TestCloneConfig_DeepCopiesTargets(t *testing.T) {
	t.Parallel()

	src := &config.Config{
		Apps: map[string]config.AppConfig{
			"web": {
				ListenPort:   30000,
				ActiveTarget: "nginx",
				Targets: []config.Target{
					{Name: "nginx", Host: "localhost", Port: 8080},
				},
			},
		},
	}

	cloned := cloneConfig(src)
	clonedApp := cloned.Apps["web"]
	clonedApp.Targets[0].Name = "apache"
	cloned.Apps["web"] = clonedApp

	if src.Apps["web"].Targets[0].Name != "nginx" {
		t.Fatalf("clone should not mutate source targets")
	}
}

func TestCheckTargetHealth_AliveAndDown(t *testing.T) {
	t.Parallel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to start test listener: %v", err)
	}
	defer ln.Close()

	addr := ln.Addr().(*net.TCPAddr)
	up := checkTargetHealth("127.0.0.1", addr.Port, 500*time.Millisecond)
	if !up.Alive {
		t.Fatalf("expected alive target, got down: %s", up.Error)
	}
	if up.Error != "" {
		t.Fatalf("unexpected error for alive target: %s", up.Error)
	}

	down := checkTargetHealth("127.0.0.1", addr.Port+1, 100*time.Millisecond)
	if down.Alive {
		t.Fatalf("expected down target")
	}
	if down.Error == "" {
		t.Fatalf("expected error message for down target")
	}
}

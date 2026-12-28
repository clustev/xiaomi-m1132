package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRegions(t *testing.T) {
	s := settings{X: 300, Y: 300, Color: "RGB24"}
	if j := makeJob(s, "local"); j == nil || j.args != "300 1 0 0 827 1169" {
		t.Fatal("expected A4 by default")
	}
	s.Regions = []region{{0, 0, 1748, 2480}}
	if makeJob(s, "local") == nil {
		t.Fatal("A5 rejected")
	}
	s.Regions = []region{{100, 0, 2480, 3508}}
	if makeJob(s, "local") != nil {
		t.Fatal("out-of-bounds scan accepted")
	}
}

func TestSingleDelivery(t *testing.T) {
	if resultTTL != 30*time.Second {
		t.Fatal("unexpected retention period")
	}
	f, err := os.CreateTemp(t.TempDir(), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt([]byte("sample"), 0); err != nil {
		t.Fatal(err)
	}
	j := &job{owner: "client", state: "Completed", mime: jpegType, file: f, jpegSize: 6, done: make(chan struct{})}
	close(j.done)
	current = j
	defer func() { current = nil }()
	if strings.Contains(status("other"), "JobInfo") {
		t.Fatal("job metadata exposed to another client")
	}
	req := httptest.NewRequest(http.MethodGet, "/NextDocument", nil)
	first := httptest.NewRecorder()
	j.deliver(first, req)
	if first.Code != 200 || first.Body.String() != "sample" || j.file != nil {
		t.Fatal("delivery did not release the result immediately")
	}
	second := httptest.NewRecorder()
	j.deliver(second, req)
	if second.Code != 404 {
		t.Fatal("result returned twice")
	}
}

func TestDisconnectedBrowser(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/scan", nil)
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	j := &job{state: "Processing", done: make(chan struct{})}
	j.deliver(httptest.NewRecorder(), req.WithContext(ctx))
	if j.state != "Canceled" {
		t.Fatal("abandoned web job still active")
	}
}

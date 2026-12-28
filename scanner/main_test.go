package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestResolutions(t *testing.T) {
	oldUUID := uuid
	uuid = "12345678-1234-1234-1234-123456789abc"
	t.Cleanup(func() { uuid = oldUUID })
	var caps struct {
		Pairs []struct {
			X int `xml:"XResolution"`
			Y int `xml:"YResolution"`
		} `xml:"Platen>PlatenInputCaps>SettingProfiles>SettingProfile>SupportedResolutions>DiscreteResolutions>DiscreteResolution"`
	}
	if err := xml.Unmarshal([]byte(capabilities()), &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps.Pairs) != 3 {
		t.Fatalf("unexpected resolution list: %v", caps.Pairs)
	}
	for i, dpi := range []int{150, 300, 600} {
		if caps.Pairs[i].X != dpi || caps.Pairs[i].Y != dpi || !strings.Contains(page, fmt.Sprintf("<option>%d</option>", dpi)) {
			t.Fatalf("missing %d dpi", dpi)
		}
		for mode, rgb := range map[string]int{"Grayscale8": 0, "RGB24": 1} {
			for _, format := range []string{pdfType, jpegType} {
				j := makeJob(settings{X: dpi, Y: dpi, Color: mode, Format: format}, "local")
				if j == nil || j.args != fmt.Sprintf("%d %d 0 0 827 1169", dpi, rgb) || j.dpi != dpi || j.mime != format {
					t.Fatalf("bad scan parameters for %d %s %s", dpi, mode, format)
				}
			}
		}
	}
	for _, xy := range [][2]int{{600, 300}, {300, 600}, {1200, 1200}, {0, 0}} {
		if makeJob(settings{X: xy[0], Y: xy[1], Color: "RGB24"}, "local") != nil {
			t.Fatalf("accepted %v", xy)
		}
	}
}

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

func TestPrinterAlerts(t *testing.T) {
	for code, want := range map[string]string{
		"trayEmptyOrOpen": "media-empty-error", "closeDoorOrCover": "cover-open-error",
		"jamInPrinter": "media-jam-error", "printerMispick": "media-needed-error",
		"cartridgeLow": "toner-low-warning", "incorrectCartridge": "", "inPowerSave": "",
	} {
		body := fmt.Sprintf(`<p:ProductStatusDyn xmlns:p="urn:hp"><p:Status><p:StatusCategory>%s</p:StatusCategory></p:Status><p:AlertTable><p:Alert><p:ProductStatusAlertID>%s</p:ProductStatusAlertID></p:Alert><p:Alert><p:ProductStatusAlertID>cartridgeMissing</p:ProductStatusAlertID></p:Alert></p:AlertTable></p:ProductStatusDyn>`, code, code)
		raw := fmt.Sprintf("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n%06X\r\n%s\r\n%06X\r\n%s\r\n0000\r\n\r\n", 72, body[:72], len(body)-72, body[72:])
		got, err := decodeHP([]byte(raw))
		if err != nil || len(got) != 2 || got[0].reason != want || got[1].reason != "marker-supply-empty-error" {
			t.Fatalf("%s: %v %v", code, got, err)
		}
		if _, err := decodeHP([]byte(raw[:len(raw)-6])); err == nil {
			t.Fatal("truncated HTTP accepted")
		}
	}
	for _, raw := range []string{"", "HTTP/1.1 500 Error\r\n\r\n", "HTTP/1.1 200 OK\r\n\r\n<ProductStatusDyn/>"} {
		if _, err := decodeHP([]byte(raw)); err == nil {
			t.Error("empty status accepted")
		}
	}
}
func TestPrinterReadDuringScan(t *testing.T) {
	device.Lock()
	defer device.Unlock()
	if _, err := readPrinter(); err == nil {
		t.Fatal("accessed USB while scanning")
	}
}

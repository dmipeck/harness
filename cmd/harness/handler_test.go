package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func TestGreetingEndpointIsGone(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/greeting", nil)
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "hello world") {
		t.Fatalf("GET /greeting still serves the Greeting fragment")
	}
}

func TestVendoredHtmxIsGone(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/htmx.min.js", nil)
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	if rec.Code == http.StatusOK && strings.Contains(rec.Body.String(), "htmx") {
		t.Fatal("vendored htmx is still served")
	}
}

func TestIndexServesChatShellAssets(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, gone := range []string{`hx-get="/greeting"`, `id="greeting"`, "htmx.min.js", "Show greeting"} {
		if strings.Contains(body, gone) {
			t.Errorf("index still contains Greeting UI %q", gone)
		}
	}
	if !strings.Contains(body, `id="app"`) {
		t.Fatal(`index missing Vue mount point id="app"`)
	}

	script := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`)
	match := script.FindStringSubmatch(body)
	if match == nil {
		t.Fatal("index does not load a built JavaScript bundle")
	}

	jsReq := httptest.NewRequest(http.MethodGet, match[1], nil)
	jsRec := httptest.NewRecorder()
	newHandler().ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("bundle %s status = %d, want %d", match[1], jsRec.Code, http.StatusOK)
	}
	bundle := jsRec.Body.String()
	for _, gone := range []string{"Show greeting", "htmx.min.js", `hx-get="/greeting"`} {
		if strings.Contains(bundle, gone) {
			t.Errorf("frontend bundle still contains Greeting UI %q", gone)
		}
	}
	for _, want := range []string{"question", "Send"} {
		if !strings.Contains(bundle, want) {
			t.Errorf("frontend bundle missing chat shell text %q", want)
		}
	}
}

func TestIndexServesShellApprovalControls(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	newHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	script := regexp.MustCompile(`src="(/assets/[^"]+\.js)"`)
	match := script.FindStringSubmatch(rec.Body.String())
	if match == nil {
		t.Fatal("index does not load a built JavaScript bundle")
	}
	jsReq := httptest.NewRequest(http.MethodGet, match[1], nil)
	jsRec := httptest.NewRecorder()
	newHandler().ServeHTTP(jsRec, jsReq)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("bundle %s status = %d, want %d", match[1], jsRec.Code, http.StatusOK)
	}
	bundle := jsRec.Body.String()
	for _, want := range []string{"Approve", "Reject", "chat:shell-request", "chat:shell-chunk", "chat:shell-result"} {
		if !strings.Contains(bundle, want) {
			t.Errorf("frontend bundle missing shell approval text %q", want)
		}
	}
}

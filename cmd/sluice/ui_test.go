package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sluice/internal/tmpl"
)

func newTestUI(t *testing.T) (*uiServer, *httptest.Server, string) {
	t.Helper()
	t.Setenv("SLUICE_HOME", filepath.Join(t.TempDir(), "home"))
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "SLUICE.md"), []byte(tmpl.Starter), 0o644); err != nil {
		t.Fatal(err)
	}
	server := &uiServer{token: "tok", startDir: project, quit: make(chan struct{})}
	httpServer := httptest.NewServer(server.routes())
	t.Cleanup(httpServer.Close)
	server.host = strings.TrimPrefix(httpServer.URL, "http://")
	return server, httpServer, project
}

func call(t *testing.T, method, url, token, body string) (int, string) {
	t.Helper()
	request, _ := http.NewRequest(method, url, strings.NewReader(body))
	request.Header.Set("X-Sluice-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var out strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := response.Body.Read(buf)
		out.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return response.StatusCode, out.String()
}

func TestUITokenAndHostChecks(t *testing.T) {
	_, httpServer, _ := newTestUI(t)
	if code, _ := call(t, "GET", httpServer.URL+"/api/state", "wrong", ""); code != http.StatusForbidden {
		t.Errorf("wrong token: %d", code)
	}
	if code, _ := call(t, "GET", httpServer.URL+"/?t=wrong", "", ""); code != http.StatusForbidden {
		t.Errorf("page with wrong token: %d", code)
	}
	if code, body := call(t, "GET", httpServer.URL+"/?t=tok", "", ""); code != 200 || !strings.Contains(body, "Harshit Singh Rathore") || !strings.Contains(body, "github.com/rathoreharshit1") || strings.Contains(body, "{{") || !strings.Contains(body, "Copyright (c) 2026") {
		t.Errorf("page: %d", code)
	}
	request, _ := http.NewRequest("GET", httpServer.URL+"/api/state", nil)
	request.Host = "evil.example"
	request.Header.Set("X-Sluice-Token", "tok")
	if response, err := http.DefaultClient.Do(request); err != nil || response.StatusCode != http.StatusForbidden {
		t.Errorf("foreign host accepted")
	}
	if code, _ := call(t, "GET", httpServer.URL+"/api/save", "tok", ""); code != http.StatusForbidden {
		t.Errorf("wrong method accepted: %d", code)
	}
}

func TestUISaveChangesFileAndRejectsBadInput(t *testing.T) {
	_, httpServer, project := newTestUI(t)
	code, body := call(t, "POST", httpServer.URL+"/api/save", "tok",
		`{"changes":{"model.default":"fast","model.allow":["fast","standard"],"input.filter":false},"rules":"# Project rules\n- Run: go test\n"}`)
	if code != 200 {
		t.Fatalf("save failed: %d %s", code, body)
	}
	data, _ := os.ReadFile(filepath.Join(project, "SLUICE.md"))
	text := string(data)
	for _, want := range []string{"default: fast", "allow: [fast, standard]", "filter: false", "- Run: go test"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if !strings.Contains(text, "LOCK: models you may switch to") {
		t.Errorf("comments were lost:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(project, "AGENTS.md")); err != nil {
		t.Errorf("sync did not generate AGENTS.md: %v", err)
	}

	for _, bad := range []string{
		`{"changes":{"model.default":"deep"}}`,   // not in allowed tiers any more
		`{"changes":{"profile":"x\ny: z"}}`,      // injection
		`{"changes":{"privacy.telemetry":true}}`, // not editable here
		`{"changes":{"model.effort":"turbo"}}`,   // invalid choice
	} {
		if code, _ := call(t, "POST", httpServer.URL+"/api/save", "tok", bad); code != http.StatusBadRequest {
			t.Errorf("accepted %s (%d)", bad, code)
		}
	}
	after, _ := os.ReadFile(filepath.Join(project, "SLUICE.md"))
	if string(after) != text {
		t.Errorf("file changed by a rejected save")
	}
}

func TestUIStateWithoutProject(t *testing.T) {
	t.Setenv("SLUICE_HOME", filepath.Join(t.TempDir(), "home"))
	server := &uiServer{token: "tok", startDir: t.TempDir(), quit: make(chan struct{})}
	httpServer := httptest.NewServer(server.routes())
	defer httpServer.Close()
	server.host = strings.TrimPrefix(httpServer.URL, "http://")
	if code, body := call(t, "GET", httpServer.URL+"/api/state", "tok", ""); code != 200 || !strings.Contains(body, `"project":false`) {
		t.Errorf("state: %d %s", code, body)
	}
}

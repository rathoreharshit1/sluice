package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"sluice/internal/about"
	"sluice/internal/compile"
	"sluice/internal/config"
)

//go:embed ui.html
var uiTemplate string

// uiPage is the page with the credits filled in.
var uiPage = strings.NewReplacer("{{COPYRIGHT}}", about.Copyright, "{{DEVELOPER}}", about.Developer, "{{LINKEDIN}}", about.LinkedIn, "{{GITHUB}}", about.GitHub).Replace(uiTemplate)

// settingKinds are the settings the page may change, and how each value is decoded.
var settingKinds = map[string]string{
	"profile": "string", "agents": "list",
	"model.default": "string", "model.allow": "list", "model.effort": "string",
	"model.max_effort": "string", "model.subagents": "string",
	"output.voice": "string", "input.filter": "bool", "input.code_map": "bool",
	"rules.auto_update": "string", "budget.report": "list",
}

type uiServer struct {
	token    string
	host     string
	startDir string
	quit     chan struct{}
}

// cmdUI serves a local page for non-terminal users. It listens on 127.0.0.1 only and every
// request needs a random token printed at startup.
func cmdUI(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("ui", flag.ContinueOnError)
	port := flags.Int("port", 0, "port to listen on (default: a free one)")
	noOpen := flags.Bool("no-open", false, "do not open the browser")
	if err := flags.Parse(args); err != nil {
		return err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	startDir := cwd
	if project := FindProject(cwd); project != "" {
		startDir = project
	}
	if err := os.Chdir(startDir); err != nil {
		return err
	}

	tokenBytes := make([]byte, 16)
	if _, err := rand.Read(tokenBytes); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(*port))
	if err != nil {
		return err
	}
	server := &uiServer{token: hex.EncodeToString(tokenBytes), startDir: startDir, quit: make(chan struct{})}
	server.host = listener.Addr().String()

	mux := server.routes()
	httpServer := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	url := "http://" + server.host + "/?t=" + server.token
	fmt.Fprintln(out, "Sluice UI is running for", startDir)
	fmt.Fprintln(out, "Open:", url)
	fmt.Fprintln(out, "Stop it with the QUIT button or Ctrl+C. It only listens on this computer.")
	if !*noOpen {
		openBrowser(url)
	}

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	go func() {
		select {
		case <-interrupt:
		case <-server.quit:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(ctx)
	}()
	if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *uiServer) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.page)
	mux.HandleFunc("/api/state", s.api(http.MethodGet, s.state))
	mux.HandleFunc("/api/save", s.api(http.MethodPost, s.save))
	mux.HandleFunc("/api/sync", s.api(http.MethodPost, s.sync))
	mux.HandleFunc("/api/toggle", s.api(http.MethodPost, s.toggle))
	mux.HandleFunc("/api/create", s.api(http.MethodPost, s.create))
	mux.HandleFunc("/api/audit", s.api(http.MethodGet, s.auditReport))
	mux.HandleFunc("/api/quit", s.api(http.MethodPost, func(*http.Request) (any, error) {
		close(s.quit)
		return map[string]string{"message": "Sluice UI stopped. You can close this tab."}, nil
	}))
	return mux
}

func openBrowser(url string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		command = exec.Command("open", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	_ = command.Start() // best effort; the URL is printed anyway
}

// allowed rejects requests for another Host (DNS rebinding) or with a wrong token.
func (s *uiServer) allowed(r *http.Request, token string) bool {
	if r.Host != s.host && r.Host != "localhost:"+strings.Split(s.host, ":")[1] {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) == 1
}

func (s *uiServer) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" || !s.allowed(r, r.URL.Query().Get("t")) {
		http.Error(w, "Not allowed. Open the link printed by `sluice ui`.", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'")
	_, _ = io.WriteString(w, uiPage)
}

func (s *uiServer) api(method string, handler func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != method || !s.allowed(r, r.Header.Get("X-Sluice-Token")) {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "not allowed"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		result, err := handler(r)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(result)
	}
}

func (s *uiServer) projectFile() (project, path string) {
	project = FindProject(s.startDir)
	if project == "" {
		return "", ""
	}
	return project, filepath.Join(project, config.FileName)
}

// settingsOf lists the values the page shows, taken from the merged (effective) config.
func settingsOf(cfg config.Config) map[string]any {
	sorted := func(items []string) []string {
		items = slices.Clone(items)
		slices.Sort(items)
		return items
	}
	return map[string]any{
		"profile": cfg.Profile, "agents": sorted(cfg.Agents),
		"model.default": cfg.DefaultTier, "model.allow": sorted(cfg.AllowTiers), "model.effort": cfg.Effort,
		"model.max_effort": cfg.MaxEffort, "model.subagents": cfg.SubagentTier,
		"output.voice": cfg.Voice, "input.filter": cfg.Filter, "input.code_map": cfg.CodeMap,
		"rules.auto_update": cfg.RulesAutoUpdate, "budget.report": sorted(cfg.Report),
	}
}

func (s *uiServer) state(*http.Request) (any, error) {
	project, path := s.projectFile()
	state := map[string]any{"version": version, "folder": s.startDir, "project": project != "", "options": config.Choices()}
	if project == "" {
		return state, nil
	}
	globalDir, _ := config.GlobalDir()
	state["disabled"] = compile.IsDisabled(globalDir, project)
	cfg, _, err := config.Load(project)
	if err != nil {
		state["error"] = err.Error()
	} else {
		state["settings"] = settingsOf(cfg)
		state["checks"] = healthChecks(project, cfg)
		state["modelNames"] = map[string]string{
			"fast": cfg.ModelFor("fast", "claude"), "standard": cfg.ModelFor("standard", "claude"), "deep": cfg.ModelFor("deep", "claude"),
		}
		state["rulesBudget"] = cfg.RulesBudgetTokens
		if here, all, err := filterSavings(project, cfg); err == nil {
			state["savings"] = map[string]any{"project": here, "all": all}
		}
	}
	if data, err := os.ReadFile(path); err == nil {
		_, body := config.SplitFile(data)
		state["rules"] = body
	}
	return state, nil
}

type saveRequest struct {
	Changes map[string]json.RawMessage `json:"changes"`
	Rules   *string                    `json:"rules"`
}

func (s *uiServer) save(r *http.Request) (any, error) {
	project, path := s.projectFile()
	if project == "" {
		return nil, errors.New("no SLUICE.md in this folder; create one first")
	}
	var request saveRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return nil, err
	}
	var edits []config.Edit
	requested := map[string]any{}
	for key, rawValue := range request.Changes {
		kind, ok := settingKinds[key]
		if !ok {
			return nil, fmt.Errorf("setting %q cannot be changed here", key)
		}
		var value any
		var err error
		switch kind {
		case "bool":
			var typed bool
			err = json.Unmarshal(rawValue, &typed)
			value = typed
		case "list":
			var typed []string
			err = json.Unmarshal(rawValue, &typed)
			value = typed
		default:
			var typed string
			err = json.Unmarshal(rawValue, &typed)
			value = typed
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		edits = append(edits, config.Edit{Key: key, Value: value})
		requested[key] = value
	}
	slices.SortFunc(edits, func(a, b config.Edit) int { return strings.Compare(a.Key, b.Key) })

	old, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	updated, err := config.ApplyEdits(old, edits, request.Rules)
	if err != nil {
		return nil, err
	}
	if bytes.Equal(old, updated) {
		return map[string]any{"message": "Nothing to save: no changes."}, nil
	}
	if err := trialMerge(project, path, updated); err != nil {
		return nil, fmt.Errorf("not saved: %w", err)
	}
	if err := backupAndWrite(path, old, updated); err != nil {
		return nil, err
	}
	if err := syncScopes(project, true, false, true, io.Discard); err != nil {
		return nil, fmt.Errorf("saved, but sync failed: %w", err)
	}

	message := "Saved and applied. New Claude Code sessions will use it."
	if cfg, _, err := config.Load(project); err == nil {
		effective := settingsOf(cfg)
		var capped []string
		for key, want := range requested {
			if !reflect.DeepEqual(effective[key], sortedIfList(want)) {
				capped = append(capped, key)
			}
		}
		if len(capped) > 0 {
			slices.Sort(capped)
			message += " Note: a stricter lock from your global or personal file kept a different value for: " + strings.Join(capped, ", ") + "."
		}
	}
	return map[string]any{"message": message}, nil
}

func sortedIfList(value any) any {
	if list, ok := value.([]string); ok {
		list = slices.Clone(list)
		slices.Sort(list)
		return list
	}
	return value
}

// trialMerge checks that the new text parses and still merges with the other scopes.
func trialMerge(project, path string, text []byte) error {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return err
	}
	var raws []*config.Raw
	for _, source := range []string{filepath.Join(globalDir, config.FileName), path, filepath.Join(project, config.LocalFileName)} {
		var raw *config.Raw
		if source == path {
			raw, err = config.Parse(text, path)
		} else {
			raw, err = config.LoadFile(source)
		}
		if err != nil {
			return err
		}
		if raw != nil {
			raws = append(raws, raw)
		}
	}
	_, err = config.Merge(raws, globalDir)
	return err
}

// backupAndWrite keeps a copy of the old file under ~/.sluice/backups, then replaces it atomically.
func backupAndWrite(path string, old, updated []byte) error {
	globalDir, err := config.GlobalDir()
	if err != nil {
		return err
	}
	stamp := time.Now().Format("20060102-150405")
	backup := filepath.Join(globalDir, "backups", stamp+"-ui", filepath.Base(filepath.Dir(path))+"-"+filepath.Base(path))
	if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(backup, old, 0o644); err != nil {
		return err
	}
	temp := path + ".sluice-tmp"
	if err := os.WriteFile(temp, updated, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func (s *uiServer) sync(*http.Request) (any, error) {
	project, _ := s.projectFile()
	if project == "" {
		return nil, errors.New("no SLUICE.md in this folder")
	}
	if err := syncScopes(project, true, false, true, io.Discard); err != nil {
		return nil, err
	}
	return map[string]string{"message": "Synced. All generated files match SLUICE.md."}, nil
}

func (s *uiServer) toggle(r *http.Request) (any, error) {
	var request struct {
		On bool `json:"on"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		return nil, err
	}
	project, _ := s.projectFile()
	if project == "" {
		return nil, errors.New("no SLUICE.md in this folder")
	}
	globalDir, err := config.GlobalDir()
	if err != nil {
		return nil, err
	}
	if request.On {
		if err := compile.SetDisabled(globalDir, project, false); err != nil {
			return nil, err
		}
		if err := syncScopes(project, true, false, true, io.Discard); err != nil {
			return nil, err
		}
		return map[string]string{"message": "Sluice is ON for this project."}, nil
	}
	if err := cmdUninstall(nil, io.Discard); err != nil {
		return nil, err
	}
	return map[string]string{"message": "Sluice is OFF for this project. Your original settings were restored; SLUICE.md is kept."}, nil
}

func (s *uiServer) create(*http.Request) (any, error) {
	if project, _ := s.projectFile(); project != "" {
		return nil, errors.New("SLUICE.md already exists here")
	}
	if err := cmdInit(nil, io.Discard); err != nil {
		return nil, err
	}
	return map[string]string{"message": "Created SLUICE.md and the agent files."}, nil
}

func (s *uiServer) auditReport(r *http.Request) (any, error) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 365 {
		return nil, errors.New("days must be between 1 and 365")
	}
	report, err := buildReport(days, r.URL.Query().Get("project") == "1")
	if err != nil {
		return nil, err
	}
	var text bytes.Buffer
	report.Render(&text)
	return map[string]string{"text": text.String()}, nil
}

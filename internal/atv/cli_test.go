package atv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestContextJSONReadsOnlySameTabPanes(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".wezterm.lua"), "config.keys = {{ key = 'v', mods = 'SUPER' }}")
	weztermPath := writeExecutable(t, t.TempDir(), "wezterm")
	runner := &fakeRunner{
		outputs: map[string]string{
			weztermPath + "\x00cli\x00list\x00--format\x00json": `[
				{"window_id":1,"tab_id":7,"pane_id":10,"title":"source","cwd":"file://host/tmp/source","tty_name":"/dev/ttys010"},
				{"window_id":1,"tab_id":7,"pane_id":11,"title":"nearby","cwd":"file://host/tmp/nearby","tty_name":"/dev/ttys011"},
				{"window_id":1,"tab_id":8,"pane_id":12,"title":"other-tab","cwd":"file://host/tmp/other","tty_name":"/dev/ttys012"}
			]`,
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0010\x00--start-line\x00-160": "source visible text",
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0011\x00--start-line\x00-160": "nearby visible text",
			"ps\x00-t\x00ttys010\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n1 0 S zsh zsh",
			"ps\x00-t\x00ttys011\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n2 0 S nvim nvim file.go",
		},
	}

	var stdout bytes.Buffer
	code := Run(testContext(), []string{"context", "--json"}, OSDeps{
		Env: envMap(map[string]string{
			"HOME":            home,
			"WEZTERM_PANE":    "10",
			"ATV_WEZTERM_CLI": weztermPath,
		}),
		Stdout: &stdout,
		Stderr: io.Discard,
		Runner: runner,
	})
	if code != 0 {
		t.Fatalf("Run returned %d", code)
	}

	var got Context
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal context: %v\n%s", err, stdout.String())
	}
	if len(got.Panes) != 2 {
		t.Fatalf("expected two same-tab panes, got %#v", got.Panes)
	}
	if got.Panes[0].Role != "source" || got.Panes[0].Pane.PaneID != 10 {
		t.Fatalf("unexpected source pane: %#v", got.Panes[0])
	}
	if got.Panes[1].Role != "nearby" || got.Panes[1].Pane.PaneID != 11 {
		t.Fatalf("unexpected nearby pane: %#v", got.Panes[1])
	}
	if strings.Contains(stdout.String(), "other-tab") {
		t.Fatalf("context should not include other tab: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), ".wezterm.lua") {
		t.Fatalf("context should include wezterm config: %s", stdout.String())
	}
}

func TestRunCodexExecWithPromptOnStdin(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".zshrc"), "bindkey '^A' beginning-of-line")
	weztermPath := writeExecutable(t, t.TempDir(), "wezterm")
	runner := &fakeRunner{
		outputs: map[string]string{
			weztermPath + "\x00cli\x00list\x00--format\x00json": `[
				{"window_id":1,"tab_id":7,"pane_id":10,"title":"work","cwd":"file://host/tmp/source","tty_name":"/dev/ttys010"}
			]`,
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0010\x00--start-line\x00-160": "go test failed\nFAIL ./...",
		},
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	code := Run(testContext(), []string{"次に押すキーを教えて"}, OSDeps{
		Env: envMap(map[string]string{
			"HOME":              home,
			"WEZTERM_PANE":      "10",
			"ATV_WEZTERM_CLI":   weztermPath,
			"ATV_CODEX_COMMAND": "codex",
			"ATV_CODEX_ARGS":    "--model gpt-5.4-mini",
		}),
		Stdout: &stdout,
		Stderr: &stderr,
		Runner: runner,
	})
	if code != 0 {
		t.Fatalf("Run returned %d stderr=%s", code, stderr.String())
	}

	if runner.runName != "codex" {
		t.Fatalf("codex command = %q", runner.runName)
	}
	if !slices.Equal(runner.runArgs[:4], []string{"exec", "--json", "--sandbox", "read-only"}) {
		t.Fatalf("unexpected codex args: %#v", runner.runArgs)
	}
	if slices.Contains(runner.runArgs, "--ephemeral") {
		t.Fatalf("codex args should persist sessions for pane resume: %#v", runner.runArgs)
	}
	if slices.Contains(runner.runArgs, "--ask-for-approval") {
		t.Fatalf("codex exec args should not include unsupported approval flag: %#v", runner.runArgs)
	}
	if !slices.Contains(runner.runArgs, "--skip-git-repo-check") {
		t.Fatalf("codex args should include skip git repo check: %#v", runner.runArgs)
	}
	if !slices.Contains(runner.runArgs, "--output-last-message") {
		t.Fatalf("codex args should include final message output file: %#v", runner.runArgs)
	}
	if !containsAdjacent(runner.runArgs, "-c", `model_reasoning_effort="low"`) {
		t.Fatalf("codex args should set low reasoning: %#v", runner.runArgs)
	}
	if !containsAdjacent(runner.runArgs, "-c", `model_verbosity="low"`) {
		t.Fatalf("codex args should set low verbosity: %#v", runner.runArgs)
	}
	if !containsAdjacent(runner.runArgs, "-c", `model_reasoning_summary="none"`) {
		t.Fatalf("codex args should disable reasoning summary: %#v", runner.runArgs)
	}
	if !slices.Contains(runner.runArgs, "--model") || !slices.Contains(runner.runArgs, "gpt-5.4-mini") {
		t.Fatalf("codex args should include ATV_CODEX_ARGS: %#v", runner.runArgs)
	}
	if stdout.String() != "final answer\n" {
		t.Fatalf("stdout should contain only final answer, got %q", stdout.String())
	}
	if !strings.Contains(runner.runStdin, "次に押すキーを教えて") {
		t.Fatalf("prompt should include query: %s", runner.runStdin)
	}
	if !strings.Contains(runner.runStdin, "原則3-5行") {
		t.Fatalf("prompt should request concise answer: %s", runner.runStdin)
	}
	for _, want := range []string{"Neovim操作コーチ", "Neovimのmode", "なぜそのキーなのか"} {
		if !strings.Contains(runner.runStdin, want) {
			t.Fatalf("prompt should request Neovim operation coaching with %q: %s", want, runner.runStdin)
		}
	}
	if !strings.Contains(runner.runStdin, "go test failed") {
		t.Fatalf("prompt should include pane text: %s", runner.runStdin)
	}
	if !strings.Contains(runner.runStdin, ".zshrc") {
		t.Fatalf("prompt should include config excerpt: %s", runner.runStdin)
	}
}

func TestRunCodexResumesSamePaneThread(t *testing.T) {
	home := t.TempDir()
	cacheDir := t.TempDir()
	weztermPath := writeExecutable(t, t.TempDir(), "wezterm")
	runner := &fakeRunner{
		outputs: map[string]string{
			weztermPath + "\x00cli\x00list\x00--format\x00json": `[
				{"window_id":1,"tab_id":7,"pane_id":10,"title":"work","cwd":"file://host/tmp/source","tty_name":"/dev/ttys010"}
			]`,
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0010\x00--start-line\x00-160": "visible text",
		},
		runStdout: `{"type":"thread.started","thread_id":"thread-for-pane-10"}` + "\n",
	}
	deps := OSDeps{
		Env: envMap(map[string]string{
			"HOME":              home,
			"WEZTERM_PANE":      "10",
			"ATV_WEZTERM_CLI":   weztermPath,
			"ATV_CODEX_COMMAND": "codex",
			"ATV_CACHE_DIR":     cacheDir,
		}),
		Stdout: io.Discard,
		Stderr: io.Discard,
		Runner: runner,
	}

	if code := Run(testContext(), []string{"最初"}, deps); code != 0 {
		t.Fatalf("first Run returned %d", code)
	}
	if slices.Contains(runner.runArgs, "resume") {
		t.Fatalf("first run should start a new thread: %#v", runner.runArgs)
	}

	if code := Run(testContext(), []string{"続き"}, deps); code != 0 {
		t.Fatalf("second Run returned %d", code)
	}
	if len(runner.runArgs) < 2 || runner.runArgs[0] != "exec" || runner.runArgs[1] != "resume" {
		t.Fatalf("second run should resume: %#v", runner.runArgs)
	}
	if !slices.Contains(runner.runArgs, "thread-for-pane-10") {
		t.Fatalf("resume args should include stored thread id: %#v", runner.runArgs)
	}
}

func TestDryRunWithoutWezTermStillBuildsPrompt(t *testing.T) {
	home := t.TempDir()
	var stdout bytes.Buffer
	code := Run(testContext(), []string{"--dry-run"}, OSDeps{
		Env: envMap(map[string]string{
			"HOME": home,
		}),
		Stdout: &stdout,
		Stderr: io.Discard,
		Runner: &fakeRunner{},
	})
	if code != 0 {
		t.Fatalf("Run returned %d", code)
	}
	if !strings.Contains(stdout.String(), "WEZTERM_PANE is not set") {
		t.Fatalf("prompt should mention missing wezterm pane: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), defaultPrompt) {
		t.Fatalf("prompt should include default prompt: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "今のNeovim状況") {
		t.Fatalf("default prompt should be Neovim-focused: %s", stdout.String())
	}
}

func TestContextRedactsSecrets(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, ".zshrc"), `export OPENAI_API_KEY="redaction-test-value-one"
export CEREBRAS_API_KEY="redaction-test-value-two"
export NORMAL_VALUE="visible"`)

	var stdout bytes.Buffer
	code := Run(testContext(), []string{"--dry-run", "確認して"}, OSDeps{
		Env: envMap(map[string]string{
			"HOME": home,
		}),
		Stdout: &stdout,
		Stderr: io.Discard,
		Runner: &fakeRunner{},
	})
	if code != 0 {
		t.Fatalf("Run returned %d", code)
	}
	if strings.Contains(stdout.String(), "redaction-test-value") {
		t.Fatalf("prompt leaked secret: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "<redacted>") {
		t.Fatalf("prompt should contain redaction marker: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "NORMAL_VALUE") {
		t.Fatalf("prompt should keep non-sensitive context: %s", stdout.String())
	}
}

func TestContextNormalizesInvalidUTF8(t *testing.T) {
	got := cleanText("ok\xfftext")
	if !strings.Contains(got, "ok\ufffdtext") {
		t.Fatalf("cleanText should replace invalid UTF-8, got %q", got)
	}
	if strings.ToValidUTF8(got, "") != got {
		t.Fatalf("cleanText returned invalid UTF-8: %q", got)
	}
}

func TestWatchContextReadsSameTabButSkipsWatchPane(t *testing.T) {
	home := t.TempDir()
	weztermPath := writeExecutable(t, t.TempDir(), "wezterm")
	runner := &fakeRunner{
		outputs: map[string]string{
			weztermPath + "\x00cli\x00list\x00--format\x00json": `[
				{"window_id":1,"tab_id":7,"pane_id":10,"title":"watch","cwd":"file://host/tmp/watch","tty_name":"/dev/ttys010"},
				{"window_id":1,"tab_id":7,"pane_id":11,"title":"work","cwd":"file://host/tmp/work","tty_name":"/dev/ttys011","is_active":true},
				{"window_id":1,"tab_id":7,"pane_id":12,"title":"logs","cwd":"file://host/tmp/logs","tty_name":"/dev/ttys012"},
				{"window_id":1,"tab_id":8,"pane_id":13,"title":"other-tab","cwd":"file://host/tmp/other","tty_name":"/dev/ttys013"}
			]`,
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0010\x00--start-line\x00-160": "@v watch\nold /question help",
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0011\x00--start-line\x00-160": "work visible text",
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0012\x00--start-line\x00-160": "logs visible text",
			"ps\x00-t\x00ttys010\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n1 0 S @v @v watch",
			"ps\x00-t\x00ttys011\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n2 0 S zsh zsh",
			"ps\x00-t\x00ttys012\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n3 0 S tail tail -f app.log",
		},
	}
	app := newApp(OSDeps{
		Env: envMap(map[string]string{
			"HOME":            home,
			"WEZTERM_PANE":    "10",
			"ATV_WEZTERM_CLI": weztermPath,
		}),
		Runner: runner,
	})

	got, err := app.collectWatchContext()
	if err != nil {
		t.Fatalf("collectWatchContext: %v", err)
	}
	if len(got.Panes) != 2 {
		t.Fatalf("expected two watched panes, got %#v", got.Panes)
	}
	if got.Panes[0].Pane.PaneID != 11 || got.Panes[0].Role != "active" {
		t.Fatalf("unexpected first pane: %#v", got.Panes[0])
	}
	if got.Panes[1].Pane.PaneID != 12 || got.Panes[1].Role != "tab" {
		t.Fatalf("unexpected second pane: %#v", got.Panes[1])
	}
	rendered := contextMarkdown(got)
	if strings.Contains(rendered, "watch") || strings.Contains(rendered, "other-tab") {
		t.Fatalf("watch context should skip watch pane and other tabs: %s", rendered)
	}
	if !strings.Contains(rendered, "work visible text") || !strings.Contains(rendered, "logs visible text") {
		t.Fatalf("watch context should include sibling pane text: %s", rendered)
	}
}

func TestWatchContextFallsBackToSourcePaneWhenItIsAlone(t *testing.T) {
	home := t.TempDir()
	weztermPath := writeExecutable(t, t.TempDir(), "wezterm")
	runner := &fakeRunner{
		outputs: map[string]string{
			weztermPath + "\x00cli\x00list\x00--format\x00json": `[
				{"window_id":1,"tab_id":7,"pane_id":10,"title":"solo","cwd":"file://host/tmp/solo","tty_name":"/dev/ttys010"}
			]`,
			weztermPath + "\x00cli\x00get-text\x00--pane-id\x0010\x00--start-line\x00-160": "solo visible text",
			"ps\x00-t\x00ttys010\x00-o\x00pid,ppid,stat,comm,args":                         "PID PPID STAT COMM ARGS\n1 0 S zsh zsh",
		},
	}
	app := newApp(OSDeps{
		Env: envMap(map[string]string{
			"HOME":            home,
			"WEZTERM_PANE":    "10",
			"ATV_WEZTERM_CLI": weztermPath,
		}),
		Runner: runner,
	})

	got, err := app.collectWatchContext()
	if err != nil {
		t.Fatalf("collectWatchContext: %v", err)
	}
	if len(got.Panes) != 1 || got.Panes[0].Pane.PaneID != 10 || got.Panes[0].Role != "source" {
		t.Fatalf("expected source pane fallback, got %#v", got.Panes)
	}
}

func TestWatchFingerprintChangesWhenPaneTextChanges(t *testing.T) {
	base := Context{
		Panes: []PaneContext{
			{Pane: Pane{PaneID: 10, Title: "work"}, Role: "active", Text: "one"},
		},
	}
	changed := base
	changed.Panes = []PaneContext{
		{Pane: Pane{PaneID: 10, Title: "work"}, Role: "active", Text: "two"},
	}
	if fingerprintContext(base) == fingerprintContext(changed) {
		t.Fatalf("fingerprint should change when pane text changes")
	}
	first := fingerprintContext(base)
	second := fingerprintContext(base)
	if first != second {
		t.Fatalf("fingerprint should be stable for same context")
	}
}

func TestWatchPromptDisablesQuestionFeatureAndRequestsList(t *testing.T) {
	prompt := buildWatchPrompt(Context{
		CWD: "/tmp/work",
		Panes: []PaneContext{
			{Pane: Pane{PaneID: 10, Title: "watch"}, Role: "tab", Text: "old output mentions /question"},
		},
		ToolReferences: []ToolReference{
			{Name: "wezterm cli help", Command: "wezterm cli --help", Content: "Usage: wezterm cli"},
		},
	})
	for _, want := range []string{"箇条書きだけ", "Neovim操作コーチ", "キー、目的、理由、確認", "Neovimのmode", "r refresh と q quit だけ", "/question は存在しない", "公式ドキュメントやweb", "## Tool References", "wezterm cli --help"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("watch prompt should contain %q:\n%s", want, prompt)
		}
	}
}

func TestBuildPromptAsksToVerifyToolClaims(t *testing.T) {
	prompt := buildPrompt(Context{
		CWD: "/tmp/work",
		ToolReferences: []ToolReference{
			{Name: "nvim version", Command: "nvim --version", Content: "NVIM v0.11.0"},
		},
	}, "nvim のキーを教えて")
	for _, want := range []string{"収集済みの設定・help・version", "公式ドキュメントやweb", "Neovimの仕様", "nvim --version", "NVIM v0.11.0"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt should contain %q:\n%s", want, prompt)
		}
	}
}

func TestBuildPromptKeepsNvimHelpAndLimitsOtherToolAdvice(t *testing.T) {
	prompt := buildPrompt(Context{
		CWD: "/tmp/work",
		ToolReferences: []ToolReference{
			{Name: "wezterm cli help", Command: "wezterm cli --help", Content: "Usage: wezterm cli"},
			{Name: "codex exec help", Command: "codex exec --help", Content: "Usage: codex exec"},
			{Name: "nvim version", Command: "nvim --version", Content: "NVIM v0.11.0"},
			{Name: "nvim help", Command: "nvim --help", Content: "Usage: nvim"},
		},
	}, "次のキーを教えて")
	for _, want := range []string{"Neovim操作コーチ", "nvim --version", "nvim --help", "wezterm cli --help", "codex exec --help", "Neovim操作に必要な範囲だけに限定"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt should contain %q:\n%s", want, prompt)
		}
	}
}

func TestParseWatchArgs(t *testing.T) {
	opts, err := parseArgs([]string{"watch", "--interval", "3", "--debounce", "1500ms"})
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.mode != "watch" {
		t.Fatalf("mode = %q", opts.mode)
	}
	if opts.interval != 3*time.Second {
		t.Fatalf("interval = %s", opts.interval)
	}
	if opts.debounce != 1500*time.Millisecond {
		t.Fatalf("debounce = %s", opts.debounce)
	}
}

type fakeRunner struct {
	outputs   map[string]string
	errors    map[string]error
	runName   string
	runArgs   []string
	runStdin  string
	runStdout string
}

func (f *fakeRunner) Output(name string, args ...string) ([]byte, error) {
	key := commandKey(name, args...)
	if err := f.errors[key]; err != nil {
		return nil, err
	}
	value, ok := f.outputs[key]
	if !ok {
		return nil, errors.New("unexpected command: " + key)
	}
	return []byte(value), nil
}

func (f *fakeRunner) Run(stdin io.Reader, stdout io.Writer, _ io.Writer, name string, args ...string) error {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	f.runName = name
	f.runArgs = append([]string(nil), args...)
	f.runStdin = string(data)
	if outputPath := outputLastMessagePath(args); outputPath != "" {
		if err := os.WriteFile(outputPath, []byte("final answer\n"), 0o600); err != nil {
			return err
		}
	}
	output := f.runStdout
	if output == "" {
		output = "codex progress that should be hidden\n"
	}
	_, _ = stdout.Write([]byte(output))
	return nil
}

func outputLastMessagePath(args []string) string {
	for index, arg := range args {
		if arg == "--output-last-message" && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

func containsAdjacent(values []string, left string, right string) bool {
	for index := 0; index+1 < len(values); index++ {
		if values[index] == left && values[index+1] == right {
			return true
		}
	}
	return false
}

func commandKey(name string, args ...string) string {
	return name + "\x00" + strings.Join(args, "\x00")
}

func envMap(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func writeFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
}

func writeExecutable(t *testing.T, dir string, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable: %v", err)
	}
	return path
}

func testContext() context.Context {
	return context.Background()
}

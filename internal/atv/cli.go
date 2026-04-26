package atv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func Run(_ context.Context, args []string, deps OSDeps) int {
	app := newApp(deps)
	if err := app.run(args); err != nil {
		_, _ = fmt.Fprintf(app.stderr, "@v: %v\n", err)
		return 1
	}
	return 0
}

type app struct {
	env    func(string) string
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	runner CommandRunner
}

type runOptions struct {
	mode     string
	dryRun   bool
	json     bool
	help     bool
	query    string
	interval time.Duration
	debounce time.Duration
}

func newApp(deps OSDeps) app {
	env := deps.Env
	if env == nil {
		env = os.Getenv
	}

	stdout := deps.Stdout
	if stdout == nil {
		stdout = io.Discard
	}

	stdin := deps.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}

	stderr := deps.Stderr
	if stderr == nil {
		stderr = io.Discard
	}

	runner := deps.Runner
	if runner == nil {
		runner = realRunner{timeout: 10 * time.Second}
	}

	return app{
		env:    env,
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		runner: runner,
	}
}

func (a app) run(args []string) error {
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}
	if opts.help {
		_, _ = fmt.Fprint(a.stdout, helpText())
		return nil
	}
	if opts.mode == "watch" {
		return a.runWatch(opts)
	}

	ctx, err := a.collectContext()
	if err != nil {
		return err
	}

	if opts.mode == "context" {
		return a.writeJSON(ctx)
	}

	prompt := buildPrompt(ctx, opts.query)
	if opts.dryRun {
		_, err = fmt.Fprint(a.stdout, prompt)
		return err
	}
	if opts.json {
		return a.writeJSON(struct {
			Context Context `json:"context"`
			Prompt  string  `json:"prompt"`
		}{
			Context: ctx,
			Prompt:  prompt,
		})
	}

	return a.runCodex(ctx, prompt)
}

func parseArgs(args []string) (runOptions, error) {
	opts := runOptions{
		query:    defaultPrompt,
		interval: defaultWatchInterval,
		debounce: defaultWatchDebounce,
	}
	queryParts := make([]string, 0, len(args))

	for index := 0; index < len(args); index++ {
		arg := args[index]
		switch arg {
		case "-h", "--help":
			opts.help = true
		case "--dry-run":
			opts.dryRun = true
		case "--json":
			opts.json = true
		case "--interval":
			value, err := nextArg(args, &index, "--interval")
			if err != nil {
				return runOptions{}, err
			}
			duration, err := parseDuration(value)
			if err != nil {
				return runOptions{}, fmt.Errorf("parse --interval: %w", err)
			}
			opts.interval = duration
		case "--debounce":
			value, err := nextArg(args, &index, "--debounce")
			if err != nil {
				return runOptions{}, err
			}
			duration, err := parseDuration(value)
			if err != nil {
				return runOptions{}, fmt.Errorf("parse --debounce: %w", err)
			}
			opts.debounce = duration
		case "context":
			if len(queryParts) == 0 && opts.mode == "" {
				opts.mode = "context"
			} else {
				queryParts = append(queryParts, arg)
			}
		case "watch":
			if len(queryParts) == 0 && opts.mode == "" {
				opts.mode = "watch"
			} else {
				queryParts = append(queryParts, arg)
			}
		case "--":
			queryParts = append(queryParts, args[index+1:]...)
			index = len(args)
		default:
			if strings.HasPrefix(arg, "-") {
				return runOptions{}, fmt.Errorf("unknown option %q", arg)
			}
			queryParts = append(queryParts, arg)
		}
	}

	if len(queryParts) > 0 {
		opts.query = strings.Join(queryParts, " ")
	}
	return opts, nil
}

func helpText() string {
	return `Usage:
  @v [question]
  @v watch [--interval 1s] [--debounce 2s]
  @v context --json
  @v --dry-run [question]

@v reads nearby WezTerm panes in the current tab, adds local terminal/editor config excerpts,
and asks Codex CLI to coach the current Neovim operation. It explains the key, purpose,
reason, and confirmation point. It does not open a new pane or paste into your shell.
Normal @v questions resume the same Codex thread when run from the same WezTerm pane.

watch keeps refreshing Neovim operation recommendations for the tab that contains the watch pane.
Type r then Enter to refresh, or q then Enter to quit.
`
}

func (a app) writeJSON(value any) error {
	encoder := json.NewEncoder(a.stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func (a app) runCodex(ctx Context, prompt string) error {
	answer, err := a.runCodexPrompt(ctx, prompt, true)
	if err != nil {
		return err
	}
	if _, err := a.stdout.Write([]byte(answer)); err != nil {
		return fmt.Errorf("write answer: %w", err)
	}
	if len(answer) > 0 && answer[len(answer)-1] != '\n' {
		_, _ = fmt.Fprintln(a.stdout)
	}
	return nil
}

func (a app) runCodexPrompt(ctx Context, prompt string, resume bool) (string, error) {
	if resume {
		threadID, _ := a.readPaneThread(ctx)
		if threadID != "" {
			answer, nextThreadID, err := a.invokeCodex(ctx, prompt, threadID)
			if err == nil {
				if nextThreadID == "" {
					nextThreadID = threadID
				}
				_ = a.writePaneThread(ctx, nextThreadID)
				return answer, nil
			}
			_ = a.removePaneThread(ctx)
		}
	}

	answer, threadID, err := a.invokeCodex(ctx, prompt, "")
	if err != nil {
		return "", err
	}
	if resume && threadID != "" {
		_ = a.writePaneThread(ctx, threadID)
	}
	return answer, nil
}

func (a app) invokeCodex(ctx Context, prompt string, resumeThreadID string) (string, string, error) {
	codexCommand := strings.TrimSpace(a.env("ATV_CODEX_COMMAND"))
	if codexCommand == "" {
		codexCommand = "codex"
	}

	lastMessageFile, err := os.CreateTemp("", "atv-codex-last-*.txt")
	if err != nil {
		return "", "", fmt.Errorf("create codex output file: %w", err)
	}
	lastMessagePath := lastMessageFile.Name()
	defer func() {
		_ = os.Remove(lastMessagePath)
	}()
	if err := lastMessageFile.Close(); err != nil {
		return "", "", fmt.Errorf("close codex output file: %w", err)
	}

	args := codexArgs(ctx, lastMessagePath, fields(a.env("ATV_CODEX_ARGS")), resumeThreadID)

	var codexStdout bytes.Buffer
	var codexStderr bytes.Buffer
	if err := a.runner.Run(bytes.NewBufferString(prompt), &codexStdout, &codexStderr, codexCommand, args...); err != nil {
		_, _ = a.stderr.Write(codexStdout.Bytes())
		_, _ = a.stderr.Write(codexStderr.Bytes())
		return "", "", err
	}

	answer, err := os.ReadFile(lastMessagePath)
	if err != nil {
		return "", "", fmt.Errorf("read codex final message: %w", err)
	}
	if len(bytes.TrimSpace(answer)) == 0 {
		answer = codexStdout.Bytes()
	}
	return string(answer), threadIDFromCodexJSON(codexStdout.String()), nil
}

func codexArgs(ctx Context, lastMessagePath string, extraArgs []string, resumeThreadID string) []string {
	configArgs := []string{
		"-c", `model_reasoning_effort="low"`,
		"-c", `model_verbosity="low"`,
		"-c", `model_reasoning_summary="none"`,
	}
	if resumeThreadID != "" {
		args := []string{
			"exec",
			"resume",
			"--json",
			"--skip-git-repo-check",
			"--output-last-message", lastMessagePath,
		}
		args = append(args, configArgs...)
		args = append(args, extraArgs...)
		args = append(args, resumeThreadID, "-")
		return args
	}

	args := []string{
		"exec",
		"--json",
		"--sandbox", "read-only",
		"--skip-git-repo-check",
		"--output-last-message", lastMessagePath,
	}
	args = append(args, configArgs...)
	args = append(args, "-C", ctx.CWD)
	args = append(args, extraArgs...)
	args = append(args, "-")
	return args
}

func threadIDFromCodexJSON(output string) string {
	for _, line := range strings.Split(output, "\n") {
		var event struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
		}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if event.Type == "thread.started" && event.ThreadID != "" {
			return event.ThreadID
		}
	}
	return ""
}

func (a app) readPaneThread(ctx Context) (string, error) {
	path, ok, err := a.paneThreadPath(ctx, false)
	if err != nil || !ok {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func (a app) writePaneThread(ctx Context, threadID string) error {
	if strings.TrimSpace(threadID) == "" {
		return nil
	}
	path, ok, err := a.paneThreadPath(ctx, true)
	if err != nil || !ok {
		return err
	}
	return os.WriteFile(path, []byte(strings.TrimSpace(threadID)+"\n"), 0o600)
}

func (a app) removePaneThread(ctx Context) error {
	path, ok, err := a.paneThreadPath(ctx, false)
	if err != nil || !ok {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (a app) paneThreadPath(ctx Context, create bool) (string, bool, error) {
	paneID := strings.TrimSpace(ctx.SourcePaneID)
	if paneID == "" {
		return "", false, nil
	}
	cacheRoot := strings.TrimSpace(a.env("ATV_CACHE_DIR"))
	if cacheRoot == "" {
		userCache, err := os.UserCacheDir()
		if err != nil {
			return "", false, err
		}
		cacheRoot = filepath.Join(userCache, "atv")
	}
	dir := filepath.Join(cacheRoot, "sessions")
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", false, err
		}
	}
	return filepath.Join(dir, "pane-"+safeCacheKey(paneID)+".thread"), true, nil
}

func safeCacheKey(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			builder.WriteRune(r)
		} else {
			builder.WriteByte('_')
		}
	}
	return builder.String()
}

func fields(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return strings.Fields(trimmed)
}

func nextArg(args []string, index *int, flag string) (string, error) {
	if *index+1 >= len(args) {
		return "", fmt.Errorf("%s requires a value", flag)
	}
	(*index)++
	return args[*index], nil
}

func parseDuration(value string) (time.Duration, error) {
	if _, ok := atoi(value); ok {
		value += "s"
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, err
	}
	if duration <= 0 {
		return 0, fmt.Errorf("duration must be positive")
	}
	return duration, nil
}

func atoi(value string) (int, bool) {
	id, err := strconv.Atoi(strings.TrimSpace(value))
	return id, err == nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, os.ErrNotExist) {
		return "not found"
	}
	return err.Error()
}

package atv

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

func (a app) collectContext() (Context, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Context{}, fmt.Errorf("get current directory: %w", err)
	}

	ctx := Context{
		SourcePaneID: strings.TrimSpace(a.env("WEZTERM_PANE")),
		CWD:          cwd,
	}

	weztermCLI, weztermErr := a.resolveWezTermCLI()
	if weztermErr != nil {
		ctx.WezTermError = weztermErr.Error()
	} else {
		ctx.WezTermCLI = weztermCLI
		if collectErr := a.collectWezTermPanes(&ctx, weztermCLI); collectErr != nil {
			ctx.WezTermError = collectErr.Error()
		}
	}

	configs, missing := a.collectConfigExcerpts()
	ctx.ConfigExcerpts = configs
	ctx.ConfigMissings = missing
	ctx.ToolReferences = a.collectToolReferences(weztermCLI)
	if len(ctx.Panes) == 0 {
		ctx.CollectedNotice = append(ctx.CollectedNotice, "WezTerm pane text was unavailable; answer from cwd and config only.")
	}

	return ctx, nil
}

func (a app) collectWatchContext() (Context, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return Context{}, fmt.Errorf("get current directory: %w", err)
	}

	ctx := Context{
		SourcePaneID: strings.TrimSpace(a.env("WEZTERM_PANE")),
		CWD:          cwd,
	}

	weztermCLI, weztermErr := a.resolveWezTermCLI()
	if weztermErr != nil {
		ctx.WezTermError = weztermErr.Error()
	} else {
		ctx.WezTermCLI = weztermCLI
		if collectErr := a.collectWatchPanes(&ctx, weztermCLI); collectErr != nil {
			ctx.WezTermError = collectErr.Error()
		}
	}

	configs, missing := a.collectConfigExcerpts()
	ctx.ConfigExcerpts = configs
	ctx.ConfigMissings = missing
	ctx.ToolReferences = a.collectToolReferences(weztermCLI)
	if len(ctx.Panes) == 0 {
		ctx.CollectedNotice = append(ctx.CollectedNotice, "No sibling panes were available in this tab; watch is using cwd and config only.")
	}

	return ctx, nil
}

func (a app) resolveWezTermCLI() (string, error) {
	if configured := strings.TrimSpace(a.env("ATV_WEZTERM_CLI")); configured != "" {
		if filepath.IsAbs(configured) {
			if isExecutable(configured) {
				return configured, nil
			}
			return "", fmt.Errorf("ATV_WEZTERM_CLI is not executable: %s", configured)
		}
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("resolve ATV_WEZTERM_CLI %q: %w", configured, err)
		}
		return path, nil
	}

	if path, err := exec.LookPath("wezterm"); err == nil {
		return path, nil
	}
	if guiPath, err := exec.LookPath("wezterm-gui"); err == nil {
		sibling := filepath.Join(filepath.Dir(guiPath), "wezterm")
		if isExecutable(sibling) {
			return sibling, nil
		}
	}

	for _, candidate := range []string{
		"/Applications/WezTerm.app/Contents/MacOS/wezterm",
		filepath.Join(a.env("HOME"), "Applications/WezTerm.app/Contents/MacOS/wezterm"),
	} {
		if isExecutable(candidate) {
			return candidate, nil
		}
	}

	return "", fmt.Errorf("wezterm CLI not found")
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode()&0o111 != 0
}

func (a app) collectWezTermPanes(ctx *Context, weztermCLI string) error {
	if ctx.SourcePaneID == "" {
		return fmt.Errorf("WEZTERM_PANE is not set")
	}

	sourceID, ok := atoi(ctx.SourcePaneID)
	if !ok {
		return fmt.Errorf("WEZTERM_PANE is not a numeric pane id: %q", ctx.SourcePaneID)
	}

	out, err := a.runner.Output(weztermCLI, "cli", "list", "--format", "json")
	if err != nil {
		return fmt.Errorf("wezterm cli list: %w", err)
	}

	var panes []Pane
	if err := json.Unmarshal(out, &panes); err != nil {
		return fmt.Errorf("parse wezterm pane list: %w", err)
	}

	sourcePane, ok := findPane(panes, sourceID)
	if !ok {
		return fmt.Errorf("source pane %d not found in wezterm list", sourceID)
	}

	for _, pane := range panes {
		if pane.TabID != sourcePane.TabID {
			continue
		}
		role := "nearby"
		if pane.PaneID == sourceID {
			role = "source"
		}
		ctx.Panes = append(ctx.Panes, a.collectPaneContext(weztermCLI, pane, role))
	}

	return nil
}

func (a app) collectWatchPanes(ctx *Context, weztermCLI string) error {
	if ctx.SourcePaneID == "" {
		return fmt.Errorf("WEZTERM_PANE is not set")
	}

	sourceID, ok := atoi(ctx.SourcePaneID)
	if !ok {
		return fmt.Errorf("WEZTERM_PANE is not a numeric pane id: %q", ctx.SourcePaneID)
	}

	out, err := a.runner.Output(weztermCLI, "cli", "list", "--format", "json")
	if err != nil {
		return fmt.Errorf("wezterm cli list: %w", err)
	}

	var panes []Pane
	if err := json.Unmarshal(out, &panes); err != nil {
		return fmt.Errorf("parse wezterm pane list: %w", err)
	}

	sourcePane, ok := findPane(panes, sourceID)
	if !ok {
		return fmt.Errorf("source pane %d not found in wezterm list", sourceID)
	}

	sameTab := make([]Pane, 0)
	for _, pane := range panes {
		if pane.TabID == sourcePane.TabID {
			sameTab = append(sameTab, pane)
		}
	}

	for _, pane := range sameTab {
		role := "tab"
		if pane.PaneID == sourceID {
			role = "source"
		} else if pane.IsActive {
			role = "active"
		}
		paneCtx := a.collectPaneContext(weztermCLI, pane, role)
		if len(sameTab) > 1 && isWatchPaneContext(paneCtx) {
			continue
		}
		ctx.Panes = append(ctx.Panes, paneCtx)
	}

	return nil
}

func isWatchPaneContext(ctx PaneContext) bool {
	ps := strings.ToLower(ctx.Ps)
	text := strings.ToLower(ctx.Text)
	return strings.Contains(ps, "@v watch") ||
		strings.Contains(ps, "atv watch") ||
		strings.Contains(text, "@v watch")
}

func findPane(panes []Pane, paneID int) (Pane, bool) {
	for _, pane := range panes {
		if pane.PaneID == paneID {
			return pane, true
		}
	}
	return Pane{}, false
}

func (a app) collectPaneContext(weztermCLI string, pane Pane, role string) PaneContext {
	text, err := a.runner.Output(
		weztermCLI,
		"cli", "get-text",
		"--pane-id", fmt.Sprint(pane.PaneID),
		"--start-line", fmt.Sprint(defaultPaneStartLine),
	)
	context := PaneContext{
		Pane: pane,
		Role: role,
		Text: boundTail(cleanText(string(text)), defaultPaneMaxBytes),
	}
	if err != nil {
		context.Text = fmt.Sprintf("[wezterm get-text failed: %s]", errText(err))
	}
	if pane.TTYName != "" {
		context.Ps = a.collectTTYProcesses(pane.TTYName)
	}
	return context
}

func (a app) collectTTYProcesses(ttyName string) string {
	tty := strings.TrimPrefix(ttyName, "/dev/")
	if tty == "" {
		return ""
	}

	out, err := a.runner.Output("ps", "-t", tty, "-o", "pid,ppid,stat,comm,args")
	if err != nil {
		return ""
	}
	return boundTail(cleanText(string(out)), 4000)
}

func (a app) collectConfigExcerpts() ([]ConfigFile, []string) {
	home := a.env("HOME")
	if home == "" {
		return nil, []string{"HOME is not set"}
	}

	candidates := []string{
		filepath.Join(home, ".wezterm.lua"),
		filepath.Join(home, ".zshrc"),
		filepath.Join(home, ".config", "nvim"),
		filepath.Join(home, ".vimrc"),
	}

	configs := make([]ConfigFile, 0, len(candidates))
	missing := make([]string, 0)
	for _, candidate := range candidates {
		excerpt, ok := readConfigExcerpt(candidate)
		if !ok {
			missing = append(missing, candidate)
			continue
		}
		configs = append(configs, ConfigFile{
			Path:    candidate,
			Content: excerpt,
		})
	}

	return configs, missing
}

func (a app) collectToolReferences(weztermCLI string) []ToolReference {
	references := make([]ToolReference, 0)
	if weztermCLI != "" {
		references = a.appendToolReference(references, "wezterm version", weztermCLI, "--version")
		references = a.appendToolReference(references, "wezterm cli help", weztermCLI, "cli", "--help")
		references = a.appendToolReference(references, "wezterm get-text help", weztermCLI, "cli", "get-text", "--help")
	}

	codexCommand := strings.TrimSpace(a.env("ATV_CODEX_COMMAND"))
	if codexCommand == "" {
		codexCommand = "codex"
	}
	references = a.appendToolReference(references, "codex version", codexCommand, "--version")
	references = a.appendToolReference(references, "codex exec help", codexCommand, "exec", "--help")
	references = a.appendToolReference(references, "codex exec resume help", codexCommand, "exec", "resume", "--help")

	references = a.appendToolReference(references, "nvim version", "nvim", "--version")
	references = a.appendToolReference(references, "nvim help", "nvim", "--help")
	return references
}

func (a app) appendToolReference(references []ToolReference, name string, command string, args ...string) []ToolReference {
	reference, ok := a.collectToolReference(name, command, args...)
	if !ok {
		return references
	}
	return append(references, reference)
}

func (a app) collectToolReference(name string, command string, args ...string) (ToolReference, bool) {
	out, err := a.runner.Output(command, args...)
	if err != nil {
		return ToolReference{}, false
	}
	content := boundTail(cleanText(string(out)), defaultToolMaxBytes)
	if content == "" {
		return ToolReference{}, false
	}
	return ToolReference{
		Name:    name,
		Command: strings.Join(append([]string{command}, args...), " "),
		Content: content,
	}, true
}

func readConfigExcerpt(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	if info.IsDir() {
		return readNvimDir(path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}

	return boundTail(redactSensitive(filterConfigLines(path, string(data))), defaultConfigMaxBytes), true
}

func readNvimDir(root string) (string, bool) {
	var parts []string
	for _, rel := range []string{"init.lua", "lua"} {
		path := filepath.Join(root, rel)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if info.IsDir() {
			_ = filepath.WalkDir(path, func(child string, entry os.DirEntry, walkErr error) error {
				if walkErr != nil || entry.IsDir() || filepath.Ext(child) != ".lua" {
					return nil
				}
				if excerpt, ok := readConfigExcerpt(child); ok {
					parts = append(parts, "## "+child+"\n"+excerpt)
				}
				return nil
			})
			continue
		}
		if excerpt, ok := readConfigExcerpt(path); ok {
			parts = append(parts, "## "+path+"\n"+excerpt)
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return boundTail(strings.Join(parts, "\n\n"), defaultConfigMaxBytes), true
}

func filterConfigLines(path string, content string) string {
	lowerPath := strings.ToLower(path)
	keywords := []string{"key", "bind", "zle", "wezterm", "pane", "tab", "nvim", "vim", "leader", "map", "codex", "@v", "path"}
	if strings.Contains(lowerPath, ".wezterm") {
		keywords = append(keywords, "config.", "act.", "action")
	}
	if strings.Contains(lowerPath, ".zshrc") {
		keywords = append(keywords, "function", "alias", "export")
	}

	lines := strings.Split(content, "\n")
	selected := make([]string, 0, len(lines))
	for index, line := range lines {
		if lineMatches(line, keywords) {
			selected = append(selected, fmt.Sprintf("%d:%s", index+1, line))
		}
	}
	if len(selected) == 0 {
		return boundTail(cleanText(content), defaultConfigMaxBytes)
	}
	return strings.Join(selected, "\n")
}

func lineMatches(line string, keywords []string) bool {
	lower := strings.ToLower(line)
	for _, keyword := range keywords {
		if strings.Contains(lower, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}

func cleanText(value string) string {
	value = strings.ToValidUTF8(value, "\ufffd")
	value = strings.ReplaceAll(value, "\x00", "")
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = redactSensitive(value)
	return strings.TrimSpace(value)
}

func redactSensitive(value string) string {
	replacements := []struct {
		pattern string
		replace string
	}{
		{
			pattern: `(?i)\b([A-Z0-9_]*(?:API_KEY|TOKEN|SECRET|PASSWORD)[A-Z0-9_]*\s*=\s*)(?:"[^"]+"|'[^']+'|[^\s#]+)`,
			replace: `${1}<redacted>`,
		},
		{
			pattern: `\bsk-proj-[A-Za-z0-9_-]{12,}`,
			replace: `sk-proj-<redacted>`,
		},
		{
			pattern: `\bsk-[A-Za-z0-9_-]{12,}`,
			replace: `sk-<redacted>`,
		},
		{
			pattern: `\bcsk-[A-Za-z0-9_-]{12,}`,
			replace: `csk-<redacted>`,
		},
	}

	redacted := value
	for _, replacement := range replacements {
		redacted = regexp.MustCompile(replacement.pattern).ReplaceAllString(redacted, replacement.replace)
	}
	return redacted
}

func boundTail(value string, maxBytes int) string {
	if maxBytes <= 0 || len(value) <= maxBytes {
		return value
	}
	return "[truncated]\n" + value[len(value)-maxBytes:]
}

func displayCWD(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "file" {
		return raw
	}
	return parsed.Path
}

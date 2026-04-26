package atv

import (
	"io"
	"time"
)

const (
	defaultPaneStartLine  = -160
	defaultPaneMaxBytes   = 8000
	defaultConfigMaxBytes = 5000
	defaultToolMaxBytes   = 4000
	defaultWatchInterval  = time.Second
	defaultWatchDebounce  = 2 * time.Second
	defaultPrompt         = "今のNeovim状況を見て、次に押すキーと理由をコーチして"
)

type OSDeps struct {
	Env    func(string) string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Runner CommandRunner
}

type CommandRunner interface {
	Output(name string, args ...string) ([]byte, error)
	Run(stdin io.Reader, stdout io.Writer, stderr io.Writer, name string, args ...string) error
}

type realRunner struct {
	timeout time.Duration
}

type Pane struct {
	WindowID    int      `json:"window_id"`
	TabID       int      `json:"tab_id"`
	PaneID      int      `json:"pane_id"`
	Workspace   string   `json:"workspace,omitempty"`
	Size        PaneSize `json:"size,omitempty"`
	Title       string   `json:"title"`
	TabTitle    string   `json:"tab_title,omitempty"`
	WindowTitle string   `json:"window_title,omitempty"`
	CWD         string   `json:"cwd"`
	CursorX     int      `json:"cursor_x,omitempty"`
	CursorY     int      `json:"cursor_y,omitempty"`
	TTYName     string   `json:"tty_name"`
	IsActive    bool     `json:"is_active"`
	IsZoomed    bool     `json:"is_zoomed,omitempty"`
}

type PaneSize struct {
	Rows        int `json:"rows,omitempty"`
	Cols        int `json:"cols,omitempty"`
	PixelWidth  int `json:"pixel_width,omitempty"`
	PixelHeight int `json:"pixel_height,omitempty"`
	DPI         int `json:"dpi,omitempty"`
}

type PaneContext struct {
	Pane Pane   `json:"pane"`
	Role string `json:"role"`
	Text string `json:"text"`
	Ps   string `json:"ps,omitempty"`
}

type Context struct {
	SourcePaneID    string          `json:"source_pane_id,omitempty"`
	CWD             string          `json:"cwd"`
	WezTermCLI      string          `json:"wezterm_cli,omitempty"`
	WezTermError    string          `json:"wezterm_error,omitempty"`
	Panes           []PaneContext   `json:"panes"`
	ConfigExcerpts  []ConfigFile    `json:"config_excerpts"`
	ToolReferences  []ToolReference `json:"tool_references,omitempty"`
	ConfigMissings  []string        `json:"config_missing,omitempty"`
	CollectedNotice []string        `json:"collected_notice,omitempty"`
}

type ConfigFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type ToolReference struct {
	Name    string `json:"name"`
	Command string `json:"command"`
	Content string `json:"content"`
}

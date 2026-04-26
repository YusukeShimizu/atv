package atv

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
)

type watchState struct {
	context        Context
	fingerprint    string
	status         string
	recommendation string
	inFlight       bool
	pending        bool
	changedAt      time.Time
}

type watchResult struct {
	kind        string
	fingerprint string
	answer      string
	err         error
}

func (a app) runWatch(opts runOptions) error {
	if opts.interval <= 0 {
		opts.interval = defaultWatchInterval
	}
	if opts.debounce <= 0 {
		opts.debounce = defaultWatchDebounce
	}

	state := watchState{
		status: "collecting tab context",
	}
	resultCh := make(chan watchResult, 1)
	inputCh := readWatchInput(a.stdin)

	ctx, err := a.collectWatchContext()
	if err != nil {
		return err
	}
	state.context = ctx
	state.fingerprint = fingerprintContext(ctx)
	state.status = "analyzing"
	renderWatch(a.stdout, state)
	startWatchAnalysis(a, resultCh, "recommendation", ctx, state.fingerprint)
	state.inFlight = true

	ticker := time.NewTicker(opts.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			nextCtx, err := a.collectWatchContext()
			if err != nil {
				state.status = "collect failed: " + err.Error()
				renderWatch(a.stdout, state)
				continue
			}
			nextFingerprint := fingerprintContext(nextCtx)
			if nextFingerprint != state.fingerprint {
				state.context = nextCtx
				state.fingerprint = nextFingerprint
				state.changedAt = time.Now()
				state.pending = true
				state.status = "tab changed; waiting for debounce"
				renderWatch(a.stdout, state)
			}
			if state.pending && !state.inFlight && time.Since(state.changedAt) >= opts.debounce {
				state.pending = false
				state.inFlight = true
				state.status = "analyzing"
				renderWatch(a.stdout, state)
				startWatchAnalysis(a, resultCh, "recommendation", state.context, state.fingerprint)
			}

		case line, ok := <-inputCh:
			if !ok {
				inputCh = nil
				continue
			}
			command := strings.TrimSpace(line)
			switch command {
			case "":
				continue
			case "q", "quit", "exit":
				_, _ = fmt.Fprintln(a.stdout)
				return nil
			case "r", "refresh":
				nextCtx, err := a.collectWatchContext()
				if err != nil {
					state.status = "collect failed: " + err.Error()
					renderWatch(a.stdout, state)
					continue
				}
				state.context = nextCtx
				state.fingerprint = fingerprintContext(nextCtx)
				state.pending = false
				if state.inFlight {
					state.pending = true
					state.changedAt = time.Now().Add(-opts.debounce)
					state.status = "refresh queued"
					renderWatch(a.stdout, state)
					continue
				}
				state.inFlight = true
				state.status = "analyzing"
				renderWatch(a.stdout, state)
				startWatchAnalysis(a, resultCh, "recommendation", state.context, state.fingerprint)
			default:
				state.status = "commands: r, q"
				renderWatch(a.stdout, state)
			}

		case result := <-resultCh:
			state.inFlight = false
			if result.err != nil {
				state.status = result.kind + " failed: " + result.err.Error()
			} else {
				state.status = "ready"
				state.recommendation = strings.TrimSpace(result.answer)
			}
			renderWatch(a.stdout, state)
			if state.pending && !state.inFlight && time.Since(state.changedAt) >= opts.debounce {
				state.pending = false
				state.inFlight = true
				state.status = "analyzing"
				renderWatch(a.stdout, state)
				startWatchAnalysis(a, resultCh, "recommendation", state.context, state.fingerprint)
			}
		}
	}
}

func readWatchInput(input io.Reader) <-chan string {
	ch := make(chan string)
	go func() {
		defer close(ch)
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			ch <- scanner.Text()
		}
	}()
	return ch
}

func startWatchAnalysis(a app, resultCh chan<- watchResult, kind string, ctx Context, fingerprint string) {
	go func() {
		answer, err := a.runCodexPrompt(ctx, buildWatchPrompt(ctx), false)
		resultCh <- watchResult{
			kind:        kind,
			fingerprint: fingerprint,
			answer:      answer,
			err:         err,
		}
	}()
}

func renderWatch(output io.Writer, state watchState) {
	_, _ = fmt.Fprint(output, "\033[H\033[2J")
	_, _ = fmt.Fprintln(output, "@v watch")
	_, _ = fmt.Fprintf(output, "- status: %s\n", state.status)
	_, _ = fmt.Fprintln(output, "- commands: r refresh | q quit")
	_, _ = fmt.Fprintln(output)

	_, _ = fmt.Fprintln(output, "Tab panes")
	if len(state.context.Panes) == 0 {
		_, _ = fmt.Fprintln(output, "- no pane text collected")
	} else {
		for _, pane := range state.context.Panes {
			title := strings.TrimSpace(pane.Pane.Title)
			if title == "" {
				title = "(untitled)"
			}
			_, _ = fmt.Fprintf(output, "- pane %d [%s] %s %s\n", pane.Pane.PaneID, pane.Role, title, displayCWD(pane.Pane.CWD))
		}
	}
	if state.context.WezTermError != "" {
		_, _ = fmt.Fprintf(output, "- wezterm: %s\n", state.context.WezTermError)
	}
	for _, notice := range state.context.CollectedNotice {
		_, _ = fmt.Fprintf(output, "- notice: %s\n", notice)
	}

	_, _ = fmt.Fprintln(output)
	_, _ = fmt.Fprintln(output, "Recommendation")
	if state.recommendation == "" {
		_, _ = fmt.Fprintln(output, "(waiting for analysis)")
	} else {
		_, _ = fmt.Fprintln(output, state.recommendation)
	}
}

func fingerprintContext(ctx Context) string {
	data, err := json.Marshal(struct {
		Panes []PaneContext `json:"panes"`
		Error string        `json:"error"`
	}{
		Panes: ctx.Panes,
		Error: ctx.WezTermError,
	})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

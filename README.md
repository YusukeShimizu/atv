# atv

`atv` backs the `@v` shell command as a Neovim-focused coach.

It reads nearby WezTerm panes in the current tab, adds small excerpts from local terminal/editor
configuration, and asks Codex CLI through `codex exec`. Those terminal, shell, WezTerm, and nvim
signals are used to judge the current Neovim state. It does not open a new pane and does not paste
into the shell.

## Usage

```sh
@v
@v 今のNeovim状況で次に押すキーは？
@v watch
@v context --json
@v --dry-run 今のpaneを説明して
```

`@v [question]` answers as a Neovim operation coach. It keeps advice centered on Neovim keys and
shortly explains what the key does, why that key fits the operation, and what to confirm afterward.
For example, a line-delete suggestion should explain that `dd` repeats the delete operator `d` so
the current line becomes the target.

`@v watch` keeps running in the pane where you start it. It watches the WezTerm tab that contains
that pane, reads sibling pane text with `wezterm cli get-text`, and refreshes recommendations when
the tab content changes. It never sends text or keys to the working panes. Watch recommendations are
also limited to Neovim operation coaching.
For tool-specific suggestions, `atv` includes local help/version excerpts for WezTerm, Codex, and
nvim, and the prompt asks Codex to prefer nvim settings/help/version for Neovim claims and verify
against official docs/web when needed.

While watching:

- Type `r` and press Enter to force a refresh.
- Type `q` and press Enter to quit.

Normal `@v [question]` calls resume the same Codex thread when they are run from the same WezTerm
pane. The pane-to-thread mapping is stored under the user cache directory. Set `ATV_CACHE_DIR` to
override that location.

## Environment

- `ATV_WEZTERM_CLI`: Optional path or command name for the WezTerm CLI.
- `ATV_CODEX_COMMAND`: Optional Codex command name. Defaults to `codex`.
- `ATV_CODEX_ARGS`: Optional extra arguments inserted after `codex exec` default options.
- `ATV_CACHE_DIR`: Optional cache directory for pane resume state.

The default Codex invocation is:

```sh
codex exec --json --sandbox read-only --skip-git-repo-check --output-last-message "$TMPFILE" \
  -c 'model_reasoning_effort="low"' \
  -c 'model_verbosity="low"' \
  -c 'model_reasoning_summary="none"' \
  -C "$PWD" -
```

`atv` suppresses Codex progress output and prints only the final message written to that file.

## Development

```sh
just ci
GOFLAGS=-buildvcs=false go build -o ~/.local/bin/atv .
ln -sf ~/.local/bin/atv ~/.local/bin/@v
```

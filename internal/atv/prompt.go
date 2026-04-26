package atv

import (
	"fmt"
	"strings"
)

const watchRecommendationPrompt = "このタブ全体のterminal状況からNeovimの状態を見て、今おすすめのNeovimキー操作・確認手順・次の一手を箇条書きでコーチして。各項目にはキー、目的、理由、確認を短く入れて"

func buildPrompt(ctx Context, query string) string {
	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery == "" {
		trimmedQuery = defaultPrompt
	}

	var builder strings.Builder
	builder.WriteString("あなたはNeovimの操作を支援するCodex CLIであり、Neovim操作コーチです。\n")
	builder.WriteString("以下の制約を守ってください。\n")
	builder.WriteString("- 日本語で簡潔に答える。原則3-5行に収める。\n")
	builder.WriteString("- まず結論を書く。必要なNeovimキー操作や確認コマンドだけを短く示す。\n")
	builder.WriteString("- Neovimのmode、visible text、nvim設定、nvim help/versionを優先して状況判断する。\n")
	builder.WriteString("- キー操作は、押すキー、何が起きるか、なぜそのキーなのか、成功したら何を確認するかを初心者向けに短く示す。\n")
	builder.WriteString("- 例: ddはdがdelete operatorで、2回押すと対象が現在行になるため行削除、という粒度で説明する。\n")
	builder.WriteString("- 不安なく進められるように、危険な操作や戻しにくい操作は先に注意する。\n")
	builder.WriteString("- terminalの実表示、nvim設定ファイル、推測を分ける。\n")
	builder.WriteString("- shell/WezTerm/Codexの助言は、Neovim操作に必要な範囲だけに限定する。\n")
	builder.WriteString("- Neovimの仕様に関わる提案は、収集済みの設定・help・versionを優先して確認し、必要なら公式ドキュメントやweb等で確認する。未確認なら未確認と明示する。\n")
	builder.WriteString("- コマンドやキー操作は提案だけにし、自動実行やpasteはしない。\n")
	builder.WriteString("- Neovim状況が見えていない場合は、見えていないと明示し、開く/確認するための最小操作だけ提案する。\n\n")
	builder.WriteString("ユーザーの質問:\n")
	builder.WriteString(trimmedQuery)
	builder.WriteString("\n\n")
	builder.WriteString("収集したcontext:\n")
	builder.WriteString(contextMarkdown(ctx))
	return builder.String()
}

func buildWatchPrompt(ctx Context) string {
	var builder strings.Builder
	builder.WriteString("あなたはNeovimの操作を支援するCodex CLIであり、Neovim操作コーチです。\n")
	builder.WriteString("以下の制約を必ず守ってください。\n")
	builder.WriteString("- 日本語で答える。\n")
	builder.WriteString("- 箇条書きだけで出す。結論、説明文、前置き、段落文は書かない。\n")
	builder.WriteString("- 1行1項目にする。各項目は短くする。\n")
	builder.WriteString("- 各項目はNeovimキー操作を主対象にし、キー、目的、理由、確認を1項目内に短く入れる。\n")
	builder.WriteString("- Neovimのmode、visible text、nvim設定、nvim help/versionを優先して状況判断する。\n")
	builder.WriteString("- 危険な操作や戻しにくい操作は先に注意する。\n")
	builder.WriteString("- terminalの実表示、nvim設定ファイル、推測を混ぜず、項目内で種別を明示する。\n")
	builder.WriteString("- shell/WezTerm/Codexの助言は、Neovim操作に必要な範囲だけに限定する。\n")
	builder.WriteString("- Neovimの仕様に関わる項目は、収集済みの設定・help・versionを優先して確認し、必要なら公式ドキュメントやweb等で確認する。未確認なら未確認と書く。\n")
	builder.WriteString("- コマンドやキー操作は提案だけにし、自動実行やpasteはしない。\n")
	builder.WriteString("- watchの操作は r refresh と q quit だけ。質問機能や /question は存在しないので提案しない。\n")
	builder.WriteString("- Neovim状況が見えていない場合は、見えていないと明示し、開く/確認するための最小操作だけ提案する。\n\n")
	builder.WriteString("依頼:\n")
	builder.WriteString(watchRecommendationPrompt)
	builder.WriteString("\n\n")
	builder.WriteString("収集したcontext:\n")
	builder.WriteString(contextMarkdown(ctx))
	return builder.String()
}

func contextMarkdown(ctx Context) string {
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("- cwd: %s\n", ctx.CWD))
	if ctx.SourcePaneID != "" {
		builder.WriteString(fmt.Sprintf("- source_pane_id: %s\n", ctx.SourcePaneID))
	}
	if ctx.WezTermCLI != "" {
		builder.WriteString(fmt.Sprintf("- wezterm_cli: %s\n", ctx.WezTermCLI))
	}
	if ctx.WezTermError != "" {
		builder.WriteString(fmt.Sprintf("- wezterm_error: %s\n", ctx.WezTermError))
	}
	for _, notice := range ctx.CollectedNotice {
		builder.WriteString(fmt.Sprintf("- notice: %s\n", notice))
	}

	builder.WriteString("\n## Panes\n")
	for _, pane := range ctx.Panes {
		builder.WriteString(fmt.Sprintf("### %s pane %d\n", pane.Role, pane.Pane.PaneID))
		builder.WriteString(fmt.Sprintf("- tab_id: %d\n", pane.Pane.TabID))
		builder.WriteString(fmt.Sprintf("- title: %s\n", pane.Pane.Title))
		builder.WriteString(fmt.Sprintf("- cwd: %s\n", displayCWD(pane.Pane.CWD)))
		if pane.Pane.TTYName != "" {
			builder.WriteString(fmt.Sprintf("- tty: %s\n", pane.Pane.TTYName))
		}
		if pane.Ps != "" {
			builder.WriteString("processes:\n```text\n")
			builder.WriteString(pane.Ps)
			builder.WriteString("\n```\n")
		}
		builder.WriteString("visible text:\n```text\n")
		builder.WriteString(pane.Text)
		builder.WriteString("\n```\n")
	}

	builder.WriteString("\n## Config Excerpts\n")
	for _, config := range ctx.ConfigExcerpts {
		builder.WriteString(fmt.Sprintf("### %s\n", config.Path))
		builder.WriteString("```text\n")
		builder.WriteString(config.Content)
		builder.WriteString("\n```\n")
	}
	if len(ctx.ConfigMissings) > 0 {
		builder.WriteString("\n## Missing Config\n")
		for _, path := range ctx.ConfigMissings {
			builder.WriteString(fmt.Sprintf("- %s\n", path))
		}
	}

	if len(ctx.ToolReferences) > 0 {
		builder.WriteString("\n## Tool References\n")
		for _, reference := range ctx.ToolReferences {
			builder.WriteString(fmt.Sprintf("### %s\n", reference.Name))
			builder.WriteString(fmt.Sprintf("- command: %s\n", reference.Command))
			builder.WriteString("```text\n")
			builder.WriteString(reference.Content)
			builder.WriteString("\n```\n")
		}
	}

	return builder.String()
}

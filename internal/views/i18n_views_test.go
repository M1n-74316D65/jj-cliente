package views_test

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/fakejj"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/views/start"
)

func assertNoRawI18nKeys(t *testing.T, texts []string) {
	t.Helper()
	prefixes := []string{
		"common_", "start_", "trust_", "workspace_", "cmdlog_",
		"log_", "details_", "describe_", "diff_", "bookmarks_",
		"oplog_", "evolog_", "annotate_", "remotes_", "askpass_",
		"rebase_", "divergence_", "hunkpicker_", "mergeeditor_",
		"msgeditor_", "palette_", "crash_",
	}
	for _, txt := range texts {
		for _, p := range prefixes {
			if strings.Contains(txt, p) {
				t.Fatalf("raw i18n key prefix %q leaked in UI text %q", p, txt)
			}
		}
	}
}

func TestI18n_StartScreenSpanishAndLiveSwitch(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangSpanish)

	picker := &app.FakeFolderPicker{}
	m := start.NewModel("jj 0.48.0", true, nil, picker)

	tt := ui.NewTester(func() { start.View(m) }, 900, 680)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "Spanish start screen labels", func() bool {
		return tt.HasText("Abrir repositorio…") &&
			tt.HasText("Clonar repositorio…") &&
			tt.HasText("Inicializar repositorio…") &&
			tt.HasText("REPOSITORIOS RECIENTES") &&
			tt.HasText("Aún no hay repositorios recientes.")
	})
	assertZeroUntracked(t, tt)
	assertNoRawI18nKeys(t, tt.Texts())

	// Toggle locale live to English and verify reactive update.
	i18n.SetLocale(i18n.LangEnglish)
	waitUI(t, tt, "English start screen after live switch", func() bool {
		return tt.HasText("Open Repository…") &&
			tt.HasText("RECENT REPOSITORIES")
	})
	assertZeroUntracked(t, tt)
}

func TestI18n_WorkspaceSpanishAndLiteralCommandLogArgv(t *testing.T) {
	t.Cleanup(func() { i18n.SetLocale(i18n.LangEnglish) })
	i18n.SetLocale(i18n.LangSpanish)

	wcNode := jj.CommitNode{
		CommitID: "1111111111111111111111111111111111111111",
		ChangeID: "mmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmmm",
		Subject:  "Localizar interfaz de usuario",
		Author:   jj.Signature{Name: "Grace Hopper", Email: "grace@example.com"},
		ChangeShort: jj.Shortest{
			Prefix: "mmmm",
			Rest:   "mmmm",
		},
		CommitShort: jj.Shortest{
			Prefix: "1111",
			Rest:   "1111",
		},
		LocalBookmarks: []jj.BookmarkRef{{Name: "main"}},
		WC:             true,
		Conflict:       true,
	}
	rootNode := jj.CommitNode{
		CommitID:  jj.RootCommitID,
		ChangeID:  jj.RootCommitID,
		Immutable: true,
		Root:      true,
	}

	r := &fakejj.Runner{
		OnStream: func(_ context.Context, fn jj.StreamFunc, _ ...string) (jj.Result, error) {
			_ = fn([]byte(encodeLogLine("@  ", wcNode)))
			_ = fn([]byte(encodeLogLine("◆  ", rootNode)))
			return jj.Result{}, nil
		},
		OnRead: func(_ context.Context, args ...string) (jj.Result, error) {
			if len(args) >= 2 && args[0] == "op" && args[1] == "log" {
				return jj.Result{Stdout: []byte("op1\n")}, nil
			}
			tpl := argAfter(args, "-T")
			if (len(args) > 0 && args[0] == "diff") || hasArg(args, "diff") || strings.Contains(tpl, "diff.files()") {
				return jj.Result{}, nil
			}
			if hasArg(args, "bookmark") {
				return jj.Result{}, nil
			}
			return jj.Result{Stdout: []byte(encodeDetailsLine(nodeToDetails(wcNode, "Localizar interfaz de usuario")))}, nil
		},
	}

	layout := jj.WorkspaceLayout{
		WorkspaceRoot: "/tmp/i18n-repo",
		RepoDir:       "/tmp/i18n-repo/.jj/repo",
	}
	_, model := newTestWorkspaceService(t, layout, r)

	tt := ui.NewTester(func() { model.View() }, 1200, 800)
	t.Cleanup(tt.Close)

	waitUI(t, tt, "Spanish workspace rendered with rows", func() bool {
		return tt.HasText("Actualizar") &&
			tt.HasText("Paleta") &&
			tt.HasText("Marcadores") &&
			tt.HasText("Cambios") &&
			tt.HasText("conflicto") &&
			tt.HasText("Copiar ID de cambio") &&
			tt.HasText("Sin cambios")
	})
	assertZeroUntracked(t, tt)
	assertNoRawI18nKeys(t, tt.Texts())

	// Open Command Log drawer and confirm literal English CLI argv appears unaltered.
	if err := tt.Click("Registro CLI"); err != nil {
		// Fall back if matched by full text prefix or signal.
		model.CmdLogOpen.Set(true)
	}
	waitUI(t, tt, "Command log drawer visible with literal jj argv", func() bool {
		return tt.HasText("Limpiar registro") &&
			tt.HasText("Cerrar registro") &&
			tt.HasText("jj op log --no-graph -n 1 -T id")
	})

	// Switch back to English at runtime and confirm live UI update.
	i18n.SetLocale(i18n.LangEnglish)
	waitUI(t, tt, "Workspace live switch back to English", func() bool {
		return tt.HasText("Refresh") &&
			tt.HasText("Palette") &&
			tt.HasText("Bookmarks") &&
			tt.HasText("Clear Log")
	})
	assertZeroUntracked(t, tt)
}

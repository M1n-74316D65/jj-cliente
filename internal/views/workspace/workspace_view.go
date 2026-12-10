// Package workspace composes the M1 read-only repository window: top toolbar,
// status/warning banners, Split(LogView | DetailsView + DiffView), Command Log
// drawer, Command Palette (Cmd+K), and focus-safe window shortcuts.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/command"
	"github.com/egoist/mygo/ui/editor"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/bridge"
	"github.com/M1n-74316D65/jj-cliente/internal/conflicts"
	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/keymap"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
	"github.com/M1n-74316D65/jj-cliente/internal/updater"
	"github.com/M1n-74316D65/jj-cliente/internal/views/annotate"
	"github.com/M1n-74316D65/jj-cliente/internal/views/askpass"
	"github.com/M1n-74316D65/jj-cliente/internal/views/bookmarks"
	"github.com/M1n-74316D65/jj-cliente/internal/views/cmdlog"
	"github.com/M1n-74316D65/jj-cliente/internal/views/crashreport"
	"github.com/M1n-74316D65/jj-cliente/internal/views/describe"
	"github.com/M1n-74316D65/jj-cliente/internal/views/details"
	diffview "github.com/M1n-74316D65/jj-cliente/internal/views/diff"
	"github.com/M1n-74316D65/jj-cliente/internal/views/divergence"
	"github.com/M1n-74316D65/jj-cliente/internal/views/evolog"
	"github.com/M1n-74316D65/jj-cliente/internal/views/hunkpicker"
	logview "github.com/M1n-74316D65/jj-cliente/internal/views/log"
	"github.com/M1n-74316D65/jj-cliente/internal/views/mergeeditor"
	"github.com/M1n-74316D65/jj-cliente/internal/views/msgeditor"
	"github.com/M1n-74316D65/jj-cliente/internal/views/oplog"
	"github.com/M1n-74316D65/jj-cliente/internal/views/rebase"
	"github.com/M1n-74316D65/jj-cliente/internal/views/remotes"
	"github.com/M1n-74316D65/jj-cliente/internal/views/toast"
)

const (
	defaultLogLimit = 500
	logPageStep     = 500
)

// Model coordinates all reactive UI state for one open repository window.
type Model struct {
	svc    *repo.Service
	prefs  *app.AppPrefs
	ctx    context.Context
	cancel context.CancelFunc

	postMu sync.RWMutex
	Post   func(fn func())

	Rows     *ui.Signal[[]logview.LogItem]
	RawRows  *ui.Signal[[]jj.LogRow]
	GraphLay graph.Layout
	LogLimit *ui.Signal[int]
	HasMore  bool

	SelectedCommitID *ui.Signal[string]
	SelectedSet      *ui.Set[string]
	RevsetDraft      *ui.Signal[string]
	ActiveRevset     *ui.Signal[string]
	RevsetError      *ui.Signal[string]
	LoadingLog       *ui.Signal[bool]

	Revision        *ui.Signal[*repo.RevisionBundle]
	RevisionVersion *ui.Signal[int]
	LoadingRev      *ui.Signal[bool]
	RevError        *ui.Signal[string]
	SelectedFile    *ui.Signal[string]
	ForceLoadPath   *ui.Signal[string]
	DiffLayout      *ui.Signal[editor.DiffLayout]

	CompareFrom  *ui.Signal[string]
	CompareTo    *ui.Signal[string]
	CompareFiles *ui.Signal[[]repo.FileDiff]

	CmdLogOpen *ui.Signal[bool]
	CmdEntries *ui.Signal[[]repo.CommandEntry]
	OpLogOpen  *ui.Signal[bool]
	AtOpID     *ui.Signal[string]

	StaleWarning    *ui.Signal[string]
	WatchWarning    *ui.Signal[string]
	SnapshotWarning *ui.Signal[string]
	ShowGitRemote   *ui.Signal[bool]
	ShowRawGraph    *ui.Signal[bool]
	SplitWidth      *ui.Signal[float32]
	DiffContext     *ui.Signal[int]
	RevsetPresets   *ui.Signal[[]string]
	Keymap          *keymap.Map
	KeymapVersion   *ui.Signal[int]

	Toasts  *toast.State
	Palette *command.State

	LeftTab         *ui.Signal[int]
	RightTab        *ui.Signal[int]
	LogState        *logview.State
	BookmarksState  *bookmarks.State
	DescribeState   *describe.State
	DivergenceState *divergence.State
	RebaseState     *rebase.State
	RemotesState    *remotes.State
	AskpassState    *askpass.State
	CrashReport     *crashreport.State
	OpLogState      *oplog.State
	DiffState       *diffview.State
	EvologState     *evolog.State
	AnnotateState   *annotate.State
	HunkPicker      *hunkpicker.State
	MsgEditor       *msgeditor.State
	MergeEditor     *mergeeditor.State

	OnOpenRepoDialog func()
	OnOpenSettings   func()
	OnCopyOverride   func(string)

	Updater           *updater.Manager
	UpdateAvail       *ui.Signal[string]
	UpdateDownloading *ui.Signal[bool]
	UpdateReady       *ui.Signal[string]
	UpdateErr         *ui.Signal[string]
	pendingUpdateMu   sync.Mutex
	pendingUpdate     *updater.AvailableUpdate

	lastStatusCtx    *ui.Context
	activated        *ui.Signal[string]
	selectedChangeID string
	staleCommitID    string
	pendingWCSelect  bool
	divOpenSeq       uint64
	bmSeq            uint64
	remotesOpenSeq   uint64
	opLogSeq         uint64
	opDetailSeq      uint64
	evologSeq        uint64
	annotateSeq      uint64
	cancelOpList     context.CancelFunc
	cancelOpDetail   context.CancelFunc
	cancelEvolog     context.CancelFunc
	cancelAnnotate   context.CancelFunc
	rebasePreviewSeq atomic.Uint64

	immEditDialogOpen   *ui.Signal[bool]
	immEditDialogMsg    *ui.Signal[string]
	immEditTargetCommit string

	abandonDialogOpen  *ui.Signal[bool]
	abandonDialogTitle *ui.Signal[string]
	abandonDialogMsg   *ui.Signal[string]
	abandonTargetIDs   []string

	restoreDialogOpen *ui.Signal[bool]
	restoreDialogMsg  *ui.Signal[string]
	restoreFromID     string
	restoreIntoID     string

	bmMoveDialogOpen *ui.Signal[bool]
	bmMoveDialogMsg  *ui.Signal[string]
	bmMoveName       string
	bmMoveTarget     string

	dropDialogOpen  *ui.Signal[bool]
	dropDialogTitle *ui.Signal[string]
	dropDialogMsg   *ui.Signal[string]
	dropAction      logview.DropAction
	dropSourceIDs   []string
	dropTargetID    string
	dropZone        logview.DropZone

	opRestoreDialogOpen *ui.Signal[bool]
	opRestoreDialogMsg  *ui.Signal[string]
	opRestoreTargetID   string

	opRevertDialogOpen *ui.Signal[bool]
	opRevertDialogMsg  *ui.Signal[string]
	opRevertTargetID   string
}

// NewModel creates a Workspace Model bound to svc and prefs.
func NewModel(svc *repo.Service, prefs *app.AppPrefs, onOpenRepo func()) *Model {
	if prefs == nil {
		prefs = app.NewAppPrefs(app.NewMemoryPrefsStore())
	}

	diffLay := editor.DiffUnified
	if prefs.DiffLayout() == "split" {
		diffLay = editor.DiffSplit
	}

	pal := command.NewState()
	pal.Label = i18n.TPeek("workspace_paletteLabel")
	pal.Placeholder = i18n.TPeek("workspace_palettePlaceholder")
	pal.EmptyText = i18n.TPeek("workspace_paletteEmpty")

	ctx, cancel := context.WithCancel(context.Background())

	m := &Model{
		svc:                 svc,
		prefs:               prefs,
		ctx:                 ctx,
		cancel:              cancel,
		HunkPicker:          hunkpicker.NewState(),
		MsgEditor:           msgeditor.NewState(),
		MergeEditor:         mergeeditor.NewState(),
		Rows:                ui.NewSignalFunc([]logview.LogItem(nil), nil),
		RawRows:             ui.NewSignalFunc([]jj.LogRow(nil), nil),
		LogLimit:            ui.NewSignal(defaultLogLimit),
		HasMore:             true,
		SelectedCommitID:    ui.NewSignal(""),
		SelectedSet:         ui.NewSet[string](),
		RevsetDraft:         ui.NewSignal("default"),
		ActiveRevset:        ui.NewSignal("default"),
		RevsetError:         ui.NewSignal(""),
		LoadingLog:          ui.NewSignal(false),
		Revision:            ui.NewSignalFunc[*repo.RevisionBundle](nil, nil),
		RevisionVersion:     ui.NewSignal(0),
		LoadingRev:          ui.NewSignal(false),
		RevError:            ui.NewSignal(""),
		SelectedFile:        ui.NewSignal(""),
		ForceLoadPath:       ui.NewSignal(""),
		DiffLayout:          ui.NewSignal(diffLay),
		CompareFrom:         ui.NewSignal(""),
		CompareTo:           ui.NewSignal(""),
		CompareFiles:        ui.NewSignalFunc([]repo.FileDiff(nil), nil),
		CmdLogOpen:          ui.NewSignal(false),
		CmdEntries:          ui.NewSignalFunc([]repo.CommandEntry(nil), nil),
		OpLogOpen:           ui.NewSignal(false),
		AtOpID:              ui.NewSignal(""),
		StaleWarning:        ui.NewSignal(""),
		WatchWarning:        ui.NewSignal(""),
		SnapshotWarning:     ui.NewSignal(""),
		ShowGitRemote:       ui.NewSignal(prefs.ShowGitRemote()),
		ShowRawGraph:        ui.NewSignal(prefs.ShowRawGraph()),
		SplitWidth:          ui.NewSignal(prefs.SplitWidth()),
		DiffContext:         ui.NewSignal(prefs.DiffContextLines()),
		RevsetPresets:       ui.NewSignalFunc(prefs.RevsetPresets(), nil),
		Keymap:              keymap.FromOverrides(prefs.Keymap()),
		KeymapVersion:       ui.NewSignal(0),
		UpdateAvail:         ui.NewSignal(""),
		UpdateDownloading:   ui.NewSignal(false),
		UpdateReady:         ui.NewSignal(""),
		UpdateErr:           ui.NewSignal(""),
		Palette:             pal,
		OnOpenRepoDialog:    onOpenRepo,
		activated:           ui.NewSignal(""),
		immEditDialogOpen:   ui.NewSignal(false),
		immEditDialogMsg:    ui.NewSignal(""),
		abandonDialogOpen:   ui.NewSignal(false),
		abandonDialogTitle:  ui.NewSignal(i18n.TPeek("workspace_dialogAbandonTitle")),
		abandonDialogMsg:    ui.NewSignal(""),
		restoreDialogOpen:   ui.NewSignal(false),
		restoreDialogMsg:    ui.NewSignal(""),
		bmMoveDialogOpen:    ui.NewSignal(false),
		bmMoveDialogMsg:     ui.NewSignal(""),
		dropDialogOpen:      ui.NewSignal(false),
		dropDialogTitle:     ui.NewSignal(i18n.TPeek("workspace_dialogConfirmDropTitle")),
		dropDialogMsg:       ui.NewSignal(""),
		opRestoreDialogOpen: ui.NewSignal(false),
		opRestoreDialogMsg:  ui.NewSignal(""),
		opRevertDialogOpen:  ui.NewSignal(false),
		opRevertDialogMsg:   ui.NewSignal(""),
		LeftTab:             ui.NewSignal(0),
		RightTab:            ui.NewSignal(0),
	}
	if svc != nil {
		svc.SetAutoSnapshot(prefs.AutoSnapshot())
	}
	m.Toasts = toast.NewState(toast.DefaultAutoHide, m.dispatch)
	m.EvologState = evolog.NewState(m.DiffLayout)
	m.EvologState.OnCopyCommitID = m.copyText
	m.AnnotateState = annotate.NewState()
	m.AnnotateState.OnSelectCommit = func(cid string) {
		if m.LeftTab != nil {
			m.LeftTab.Set(0)
		}
		m.selectCommitByPrefix(cid)
	}
	m.AnnotateState.OnSelectFile = func(path string) {
		m.SelectedFile.Set(path)
	}
	m.DescribeState = describe.NewState()
	m.DescribeState.OnDescribe = func(commitID, text string) {
		m.DescribeRevision(commitID, text)
	}
	m.DescribeState.OnCommit = func(msg string) {
		m.CommitWorkingCopy(msg)
	}
	m.DivergenceState = divergence.NewState()
	m.DivergenceState.OnSelectPair = func(fromRev, toRev string) {
		if m.svc == nil {
			return
		}
		seq := m.divOpenSeq
		m.svc.LoadInterdiff(fromRev, toRev, func(files []repo.FileDiff, err error) {
			m.dispatch(func() {
				if m.divOpenSeq != seq {
					return
				}
				m.DivergenceState.SetInterdiff(files, err)
			})
		})
	}
	m.DivergenceState.OnConverge = func(changeID string) {
		m.ConvergeChange(changeID)
	}
	m.DivergenceState.OnAbandonCopy = func(commitID string) {
		m.executeAbandon([]string{commitID})
	}
	m.RebaseState = rebase.NewState()
	m.RebaseState.OnRequestPreview = m.requestRebasePreview
	m.RebaseState.OnConfirm = m.ExecuteRebase
	m.RemotesState = remotes.NewState()
	m.RemotesState.OnRunFetch = func(args []string, onLine func(string), onDone func(repo.WriteResult)) func() {
		return m.runRemoteWrite("Git fetch", args, onLine, func(res repo.WriteResult) {
			if onDone != nil {
				onDone(res)
			}
			if res.Err == nil {
				if m.Toasts != nil {
					m.Toasts.Push("Fetch complete", toast.SeverityInfo, "", nil)
				}
				m.Refresh()
			}
		})
	}
	m.RemotesState.OnRunPushDryRun = func(opts jj.GitPushOpts, onDone func(repo.WriteResult)) func() {
		return m.runRemoteWrite("Git push (dry-run)", jj.GitPushArgs(opts), nil, onDone)
	}
	m.RemotesState.OnRunPush = func(opts jj.GitPushOpts, onLine func(string), onDone func(repo.WriteResult)) func() {
		return m.runRemoteWrite("Git push", jj.GitPushArgs(opts), onLine, func(res repo.WriteResult) {
			if onDone != nil {
				onDone(res)
			}
			if res.Err == nil {
				if m.Toasts != nil {
					m.Toasts.Push("Push complete", toast.SeverityInfo, "", nil)
				}
				m.Refresh()
			}
		})
	}
	m.RemotesState.OnDescribeCommit = func(commitID string) {
		m.RemotesState.Open.Set(false)
		m.selectCommitByPrefix(commitID)
		if m.DescribeState != nil && m.DescribeState.InputEl.Valid() {
			m.DescribeState.InputEl.Focus()
		}
	}
	m.RemotesState.OnSelectCommit = func(commitID string) {
		m.RemotesState.Open.Set(false)
		m.selectCommitByPrefix(commitID)
	}
	m.RemotesState.OnMoveBookmark = func(name, targetRev string) {
		m.RemotesState.Open.Set(false)
		m.SetBookmark(name, targetRev)
	}
	m.RemotesState.OnRefreshRemotes = func() {
		m.reloadRemotesAndBookmarks()
	}
	m.AskpassState = askpass.NewState(askpass.NewFallbackStore(askpass.MyGoSecretStore{}))
	m.AskpassState.OnSecretUsed = func(sec string) {
		app.RegisterCrashSecret(sec)
		if m.svc != nil {
			m.svc.RegisterSecret(sec)
		}
	}
	m.OpLogState = oplog.NewState()
	m.OpLogState.OnSelectOp = func(op jj.OpEntry) {
		m.selectOpEntry(op)
	}
	m.OpLogState.OnExitAtOp = func() {
		m.ExitAtOp()
	}
	m.OpLogState.OnCompareDiff = func(fromOp, toOp string, patch bool) {
		m.loadOpDiff(fromOp, toOp, patch)
	}
	m.OpLogState.OnClearCompare = func() {
		if m.OpLogState == nil {
			return
		}
		m.OpLogState.CompareFromOpID.Set("")
		m.OpLogState.DetailMode.Set(oplog.DetailModeShow)
		if sel := m.OpLogState.SelectedOpID.Peek(); sel != "" {
			m.loadOpShow(sel, m.OpLogState.ShowPatch.Peek())
		}
	}
	m.OpLogState.OnTogglePatch = func(patch bool) {
		if m.OpLogState == nil {
			return
		}
		m.OpLogState.ShowPatch.Set(patch)
		if m.OpLogState.DetailMode.Peek() == oplog.DetailModeDiff {
			if from := m.OpLogState.CompareFromOpID.Peek(); from != "" {
				if to := m.OpLogState.SelectedOpID.Peek(); to != "" {
					m.loadOpDiff(from, to, patch)
					return
				}
			}
		}
		if sel := m.OpLogState.SelectedOpID.Peek(); sel != "" {
			m.loadOpShow(sel, patch)
		}
	}
	m.OpLogState.OnRequestRestore = func(op jj.OpEntry) {
		m.ConfirmOpRestore(op)
	}
	m.OpLogState.OnRequestRevert = func(op jj.OpEntry) {
		m.ConfirmOpRevert(op)
	}
	m.OpLogState.OnRefresh = func() {
		m.RefreshOpLog()
	}
	m.OpLogState.OnClose = func() {
		m.OpLogOpen.Set(false)
	}
	m.BookmarksState = bookmarks.NewState(m.SelectedCommitID, m.ShowGitRemote)
	m.BookmarksState.ReadOnly = m.isReadOnlyAtOp
	m.BookmarksState.OnCreate = func(name, rev string) {
		m.CreateBookmark(name, rev)
	}
	m.BookmarksState.OnSet = func(name, rev string) {
		m.SetBookmark(name, rev)
	}
	m.BookmarksState.OnMove = func(name, toRev string) {
		m.ConfirmMoveBookmark(name, toRev)
	}
	m.BookmarksState.OnRename = func(oldName, newName string) {
		m.RenameBookmark(oldName, newName)
	}
	m.BookmarksState.OnDelete = func(name string) {
		m.DeleteBookmark(name)
	}
	m.BookmarksState.OnForget = func(name string) {
		m.ForgetBookmark(name)
	}
	m.BookmarksState.OnTrack = func(symbol string) {
		m.TrackBookmark(symbol)
	}
	m.BookmarksState.OnUntrack = func(symbol string) {
		m.UntrackBookmark(symbol)
	}
	m.BookmarksState.OnSelectCommit = func(commitID string) {
		if commitID != "" {
			m.SelectedCommitID.Set(commitID)
		}
	}

	m.LogState = &logview.State{
		ReadOnly:         m.isReadOnlyAtOp,
		Items:            m.Rows,
		SelectedCommitID: m.SelectedCommitID,
		SelectedSet:      m.SelectedSet,
		RevsetDraft:      m.RevsetDraft,
		ActiveRevset:     m.ActiveRevset,
		RevsetError:      m.RevsetError,
		Loading:          m.LoadingLog,
		OnApplyRevset: func(rev string) {
			m.ApplyRevset(rev)
		},
		OnLoadMore: func(last int) {
			m.LoadMore(last)
		},
		OnActivateRow: func(it logview.LogItem) {
			m.activated.Set(it.Key())
			m.SelectedCommitID.Set(it.Key())
			m.loadRevision(it.Key())
		},
		OnCopyText: m.copyText,
		OnCompareWithWC: func(commitID string) {
			m.CompareWithWorkingCopy(commitID)
		},
		OnShowAncestors: func(commitID string) {
			rev := "::" + commitID
			m.RevsetDraft.Set(rev)
			m.ApplyRevset(rev)
		},
		OnNewChild: func(commitID string) {
			m.NewChild(commitID)
		},
		OnNewMerge: func(commitIDs []string) {
			m.NewMerge(commitIDs)
		},
		OnNewAfter: func(commitID string) {
			m.NewAfter(commitID)
		},
		OnNewBefore: func(commitID string) {
			m.NewBefore(commitID)
		},
		OnEdit: func(row jj.LogRow) {
			m.EditRevision(row)
		},
		OnAbandon: func(rows []jj.LogRow, confirm bool) {
			m.AbandonRevisions(rows, confirm)
		},
		OnDuplicate: func(commitIDs []string) {
			m.DuplicateRevisions(commitIDs)
		},
		OnRevert: func(commitIDs []string) {
			m.RevertRevisions(commitIDs)
		},
		OnRestoreFromParent: func(row jj.LogRow) {
			m.RestoreFromParent(row)
		},
		OnParallelize: func(commitIDs []string) {
			m.ParallelizeRevisions(commitIDs)
		},
		OnSimplifyParents: func(commitIDs []string) {
			m.SimplifyParents(commitIDs)
		},
		OnSquashIntoParent: func(row jj.LogRow) {
			m.SquashIntoParent(row)
		},
		OnSplit: func(row jj.LogRow) {
			m.SplitRevision(row, "")
		},
		OnSquashInteractive: func(row jj.LogRow) {
			m.SquashInteractive(row)
		},
		OnRestoreInteractive: func(row jj.LogRow) {
			m.RestoreInteractive(row)
		},
		OnDiffEdit: func(row jj.LogRow) {
			m.DiffEditRevision(row)
		},
		OnOpenRebase: func(commitIDs []string) {
			m.OpenRebase(commitIDs)
		},
		OnResolveDivergence: func(changeID, commitID string) {
			m.OpenDivergence(changeID, commitID)
		},
		OnResolveConflicts: func(row jj.LogRow) {
			m.ResolveConflictsForRow(row)
		},
		HoverTargetCommit: ui.NewSignal(""),
		HoverZone:         ui.NewSignal(logview.ZoneNone),
		HoverCommand:      ui.NewSignal(""),
		OnDropRevisions: func(sourceIDs []string, targetCommitID string, zone logview.DropZone, action logview.DropAction) {
			m.HandleDropRevisions(sourceIDs, targetCommitID, zone, action)
		},
		OnDropBookmark: func(bookmarkName, targetCommitID string) {
			m.ConfirmMoveBookmark(bookmarkName, targetCommitID)
		},
		Presets: m.RevsetPresets,
		Keymap:  m.Keymap,
		OnFocusDescribe: func() {
			if m.DescribeState != nil && m.DescribeState.InputEl.Valid() {
				m.DescribeState.InputEl.Focus()
			}
		},
		OnFocusBookmarks: func() {
			if m.LeftTab != nil {
				m.LeftTab.Set(1)
			}
		},
		OnNextConflict: func() {
			m.JumpToConflict(+1)
		},
		OnPrevConflict: func() {
			m.JumpToConflict(-1)
		},
	}

	m.DiffState = &diffview.State{
		ReadOnly:        m.isReadOnlyAtOp,
		Revision:        m.Revision,
		CompareFrom:     m.CompareFrom,
		CompareTo:       m.CompareTo,
		CompareFiles:    m.CompareFiles,
		SelectedFile:    m.SelectedFile,
		Layout:          m.DiffLayout,
		ContextLines:    m.DiffContext,
		RevisionVersion: m.RevisionVersion,
		ForceLoadPath:   m.ForceLoadPath,
		OnToggleLayout: func() {
			m.ToggleDiffLayout()
		},
		OnClearCompare: func() {
			m.ClearCompare()
		},
		OnResolveFile: func(file repo.FileDiff) {
			if b := m.Revision.Peek(); b != nil {
				m.ResolveFile(b.Details.CommitID, file)
			}
		},
		OnResolveAll: func() {
			if b := m.Revision.Peek(); b != nil {
				var conflicted []repo.FileDiff
				for _, f := range b.Files {
					if f.Meta.Conflict {
						conflicted = append(conflicted, f)
					}
				}
				m.ResolveFiles(b.Details.CommitID, conflicted)
			}
		},
	}

	if svc != nil {
		svc.CommandLog().SetOnUpdate(func() {
			entries := svc.CommandLog().Entries()
			m.dispatch(func() {
				m.CmdEntries.Set(entries)
			})
		})
	}

	return m
}

// View renders the complete repository window and attaches reactive watches,
// shortcuts, command palette, and cleanup hooks.
func (m *Model) View() {
	c := ui.Current()
	m.lastStatusCtx = c
	m.postMu.Lock()
	if m.Post == nil {
		m.Post = c.Post
	}
	m.postMu.Unlock()

	m.Refresh()

	ui.Watch(m.SelectedCommitID.Get, func(cid, prev string) {
		if cid == "" || cid == prev {
			return
		}
		m.loadRevision(cid)
	})

	ui.Watch(m.RightTab.Get, func(tab, prev int) {
		if tab == prev {
			return
		}
		switch tab {
		case 1:
			m.refreshEvolog(m.SelectedCommitID.Peek())
		case 2:
			m.refreshAnnotate()
		}
	})

	ui.Watch(m.SelectedFile.Get, func(path, prev string) {
		if path != prev && m.RightTab != nil && m.RightTab.Peek() == 2 {
			m.refreshAnnotate()
		}
	})

	ui.Watch(m.SplitWidth.Get, func(w, prev float32) {
		if w != prev && w >= 200 && m.prefs != nil {
			_ = m.prefs.SetSplitWidth(w)
		}
	})

	ui.Watch(i18n.Locale.Get, func(string, string) {
		m.Palette.Placeholder = i18n.TPeek("workspace_palettePlaceholder")
		m.Palette.EmptyText = i18n.TPeek("workspace_paletteEmpty")
	})

	// Register window-global modified shortcuts reactively when Keymap changes.
	// Unmodified / Shift-only keys live strictly on revList.OnKey.
	keymapVer := func() int {
		if m.KeymapVersion == nil {
			return 0
		}
		return m.KeymapVersion.Get()
	}
	ui.DynamicOn(keymapVer, func(int) {
		km := m.Keymap
		if km == nil {
			km = keymap.DefaultMap()
		}
		bindGlobal := func(actionID string, fn func()) {
			sc := km.Global(actionID)
			if sc.IsZero() || sc.Mods == 0 {
				return
			}
			ui.Shortcut(sc.Mods, sc.Key, fn)
		}
		bindGlobal(keymap.ActionGlobalPalette, func() {
			m.Palette.Open.Set(true)
		})
		bindGlobal(keymap.ActionGlobalRefresh, func() {
			m.Refresh()
		})
		bindGlobal(keymap.ActionGlobalCmdLog, func() {
			m.ToggleCmdLog()
		})
		bindGlobal(keymap.ActionGlobalOpLog, func() {
			m.ToggleOpLog()
		})
		bindGlobal(keymap.ActionGlobalFocusRevset, func() {
			if m.LogState != nil && m.LogState.RevsetInputEl.Valid() {
				m.LogState.RevsetInputEl.Focus()
			}
		})
		bindGlobal(keymap.ActionGlobalDiffMode, func() {
			m.ToggleDiffLayout()
		})
		bindGlobal(keymap.ActionGlobalFetch, func() {
			if !m.isReadOnlyAtOp() {
				m.OpenFetch()
			}
		})
		bindGlobal(keymap.ActionGlobalPush, func() {
			if !m.isReadOnlyAtOp() {
				m.OpenPush()
			}
		})
		bindGlobal(keymap.ActionGlobalOpenRepo, func() {
			if m.OnOpenRepoDialog != nil {
				m.OnOpenRepoDialog()
			}
		})
		bindGlobal(keymap.ActionGlobalSettings, func() {
			if m.OnOpenSettings != nil {
				m.OnOpenSettings()
			}
		})
		bindGlobal(keymap.ActionGlobalUndo, func() {
			if !ui.Current().FocusTakesText() && !m.isReadOnlyState() {
				m.Undo()
			}
		})
		bindGlobal(keymap.ActionGlobalRedo, func() {
			if !ui.Current().FocusTakesText() && !m.isReadOnlyState() {
				m.Redo()
			}
		})
		bindGlobal(keymap.ActionGlobalDescribeSave, func() {
			if !ui.Current().FocusTakesText() && !m.isReadOnlyState() && m.DescribeState != nil {
				m.DescribeState.SaveDescribe()
			}
		})
		bindGlobal(keymap.ActionGlobalCommit, func() {
			if !ui.Current().FocusTakesText() && !m.isReadOnlyState() && m.DescribeState != nil {
				m.DescribeState.Commit()
			}
		})
	})

	ui.OnCleanup(func() {
		m.Close()
	})

	layout := m.svc.Layout()
	repoTitle := filepath.Base(layout.WorkspaceRoot)
	if repoTitle == "" || repoTitle == "." {
		repoTitle = layout.WorkspaceRoot
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Top Toolbar.
		ui.DynamicOn(i18n.Locale.Get, func(string) {
			ui.Row().Role(ui.RoleToolbar).Label(i18n.TPeek("workspace_toolbarLabel")).Style(theme.ToolbarStyle, s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(repoTitle).Style(s.FontSize(14), s.FontWeight(s.Bold))
					if layout.IsSecondary {
						ui.Text(i18n.TPeek("workspace_secondaryBadge")).Style(theme.Pill(theme.BadgeWorkspaceBG, theme.BadgeWorkspaceText))
					}
					if layout.Colocated {
						ui.Text(i18n.TPeek("workspace_colocatedBadge")).Style(theme.Pill(theme.BadgeTagBG, theme.BadgeTagText))
					}
					ui.Show(m.LoadingLog.Get, func() {
						ui.Text(func() string { return i18n.T("workspace_refreshing") }).Style(theme.MutedSmall)
					})
				})

				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Button(i18n.TPeek("workspace_fetch")).Style(s.Padding(3, 8), s.FontSize(12)).
						Disabled(m.isReadOnlyAtOp).
						OnClick(func() {
							m.OpenFetch()
						})
					ui.Button(i18n.TPeek("workspace_push")).Style(s.Padding(3, 8), s.FontSize(12)).
						Disabled(m.isReadOnlyAtOp).
						OnClick(func() {
							m.OpenPush()
						})
					ui.Button(i18n.TPeek("workspace_undo")).Style(s.Padding(3, 8), s.FontSize(12)).
						Disabled(m.isReadOnlyAtOp).
						OnClick(func() {
							m.Undo()
						})
					ui.Button(i18n.TPeek("workspace_redo")).Style(s.Padding(3, 8), s.FontSize(12)).
						Disabled(m.isReadOnlyAtOp).
						OnClick(func() {
							m.Redo()
						})
					ui.Button(i18n.TPeek("common_refresh")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
						m.Refresh()
					})
					ui.Show(func() bool { return !m.OpLogOpen.Get() }, func() {
						ui.Button(i18n.TPeek("workspace_opLog")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
							m.ToggleOpLog()
						})
					})
					ui.Show(m.OpLogOpen.Get, func() {
						ui.Button(i18n.TPeek("workspace_hideOpLog")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
							m.ToggleOpLog()
						})
					})
					ui.Button(func() string {
						if m.CmdLogOpen.Get() {
							return i18n.T("workspace_hideCmdLog")
						}
						return i18n.Tf("workspace_commandLogCount", map[string]any{"count": len(m.CmdEntries.Get())})
					}).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
						m.ToggleCmdLog()
					})
					ui.Button(i18n.TPeek("workspace_palette")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
						m.Palette.Open.Set(true)
					})
					if m.OnOpenRepoDialog != nil {
						ui.Button(i18n.TPeek("workspace_openEllipsis")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
							m.OnOpenRepoDialog()
						})
					}
					if m.OnOpenSettings != nil {
						ui.Button(i18n.TPeek("workspace_settings")).Style(s.Padding(3, 10), s.FontSize(12)).OnClick(func() {
							m.OnOpenSettings()
						})
					}
				})
			})
		})

		// Read-only --at-op time-travel warning banner.
		ui.Show(func() bool { return m.AtOpID.Get() != "" }, func() {
			ui.Row().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.WarnBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.WarnBannerBorder),
			).Children(func() {
				ui.Text(func() string {
					return i18n.Tf("workspace_atOpBanner", map[string]any{"opId": oplog.ShortOpID(m.AtOpID.Get())})
				}).Style(s.TextColor(theme.WarnBannerText), s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.Width(s.Fill))
				ui.Button(func() string { return i18n.T("workspace_returnPresent") }).Style(s.Padding(2, 8), s.FontSize(11)).OnClick(func() {
					m.ExitAtOp()
				})
			})
		})

		// Non-fatal / persistent operational warning banners.
		ui.Show(func() bool { return m.StaleWarning.Get() != "" }, func() {
			ui.Row().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.WarnBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.WarnBannerBorder),
			).Children(func() {
				ui.Text(func() string { return i18n.T("workspace_staleBanner") }).Style(s.TextColor(theme.WarnBannerText), s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Text(m.StaleWarning).Style(theme.MutedSmall, s.Grow(1), s.Width(s.Fill), s.Ellipsis("…"))
				ui.Button(func() string { return i18n.T("workspace_updateStale") }).Style(s.Padding(2, 8), s.FontSize(11)).
					Disabled(m.isReadOnlyAtOp).
					OnClick(func() {
						m.UpdateStaleWorkingCopy()
					})
			})
		})

		ui.Show(func() bool { return m.WatchWarning.Get() != "" }, func() {
			ui.Row().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.WarnBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.WarnBannerBorder),
			).Children(func() {
				ui.Text(m.WatchWarning).Style(s.TextColor(theme.WarnBannerText), s.FontSize(12), s.Grow(1), s.Width(s.Fill))
				ui.Button(func() string { return i18n.T("common_dismiss") }).Style(s.Padding(1, 6), s.FontSize(11)).OnClick(func() {
					m.WatchWarning.Set("")
				})
			})
		})

		ui.Show(func() bool {
			if m.Updater == nil || !m.Updater.Enabled() {
				return false
			}
			return (m.UpdateAvail != nil && m.UpdateAvail.Get() != "") ||
				(m.UpdateReady != nil && m.UpdateReady.Get() != "") ||
				(m.UpdateDownloading != nil && m.UpdateDownloading.Get()) ||
				(m.UpdateErr != nil && m.UpdateErr.Get() != "")
		}, func() {
			ui.Row().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.InfoBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.InfoBannerBorder),
			).Children(func() {
				ui.Show(func() bool { return m.UpdateErr != nil && m.UpdateErr.Get() != "" }, func() {
					ui.Text(func() string { return m.UpdateErr.Get() }).
						Style(s.TextColor(theme.DangerBannerText), s.FontSize(12), s.Grow(1), s.Width(s.Fill))
				})
				ui.Show(func() bool { return m.UpdateReady != nil && m.UpdateReady.Get() != "" }, func() {
					ui.Text(func() string {
						return i18n.Tf("updater_ready", map[string]any{"version": m.UpdateReady.Get()})
					}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.Width(s.Fill))
					ui.Button(func() string { return i18n.T("updater_relaunchBtn") }).Style(s.Padding(2, 10), s.FontSize(11)).OnClick(func() {
						m.RelaunchApp()
					})
				})
				ui.Show(func() bool {
					return m.UpdateDownloading != nil && m.UpdateDownloading.Get() && (m.UpdateReady == nil || m.UpdateReady.Get() == "")
				}, func() {
					ui.Text(func() string {
						ver := ""
						if m.UpdateAvail != nil {
							ver = m.UpdateAvail.Get()
						}
						return i18n.Tf("updater_installing", map[string]any{"version": ver})
					}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(12), s.Grow(1), s.Width(s.Fill))
				})
				ui.Show(func() bool {
					return m.UpdateAvail != nil && m.UpdateAvail.Get() != "" &&
						(m.UpdateDownloading == nil || !m.UpdateDownloading.Get()) &&
						(m.UpdateReady == nil || m.UpdateReady.Get() == "") &&
						(m.UpdateErr == nil || m.UpdateErr.Get() == "")
				}, func() {
					ui.Text(func() string {
						return i18n.Tf("updater_bannerAvailable", map[string]any{"version": m.UpdateAvail.Get()})
					}).Style(s.TextColor(theme.InfoBannerText), s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1), s.Width(s.Fill))
					ui.Button(func() string { return i18n.T("updater_installBtn") }).Style(s.Padding(2, 10), s.FontSize(11)).OnClick(func() {
						m.InstallPendingUpdate()
					})
				})
				ui.Button(func() string { return i18n.T("common_dismiss") }).Style(s.Padding(1, 6), s.FontSize(11)).OnClick(func() {
					m.DismissUpdateBanner()
				})
			})
		})

		ui.Show(func() bool { return m.SnapshotWarning.Get() != "" }, func() {
			ui.Row().Role(ui.RoleAlert).Style(
				s.Width(s.Fill),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Background(theme.WarnBannerBG),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(theme.WarnBannerBorder),
			).Children(func() {
				ui.Text(m.SnapshotWarning).Style(s.TextColor(theme.WarnBannerText), s.FontSize(12), s.Grow(1), s.Width(s.Fill))
				ui.Button(func() string { return i18n.T("common_dismiss") }).Style(s.Padding(1, 6), s.FontSize(11)).OnClick(func() {
					m.SnapshotWarning.Set("")
				})
			})
		})

		// Primary Split Pane: Log/Bookmarks tabs on left, Details + Diff on right.
		ui.Split(m.SplitWidth, func() {
			ui.Column().Role(ui.RoleRegion).Label(i18n.TPeek("workspace_leftRegionLabel")).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.DynamicOn(i18n.Locale.Get, func(string) {
					ui.Tabs(m.LeftTab, i18n.TPeek("workspace_tabLog"), i18n.TPeek("workspace_tabBookmarks"))
				})
				ui.TabPanels(m.LeftTab, func() {
					logview.View(m.LogState)
				}, func() {
					bookmarks.View(m.BookmarksState)
				}).Style(s.Grow(1), s.Width(s.Fill))
			})
		}, func() {
			ui.Column().Role(ui.RoleRegion).Label(i18n.TPeek("workspace_rightRegionLabel")).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				details.View(m.Revision, m.LoadingRev, m.RevError, m.copyText, func(targetID string) {
					m.SelectedCommitID.Set(targetID)
				}, m.DescribeState, m.OpenDivergence)
				ui.DynamicOn(i18n.Locale.Get, func(string) {
					ui.Tabs(m.RightTab, i18n.TPeek("workspace_tabChanges"), i18n.TPeek("workspace_tabEvolog"), i18n.TPeek("workspace_tabAnnotate"))
				})
				ui.TabPanels(m.RightTab, func() {
					diffview.View(m.DiffState)
				}, func() {
					evolog.View(m.EvologState)
				}, func() {
					annotate.View(m.AnnotateState)
				}).Style(s.Grow(1), s.Width(s.Fill))
			})
		}).Limits(ui.SplitLimits{
			FirstMin:  280,
			SecondMin: 320,
		}).Style(s.Grow(1), s.Width(s.Fill))

		// Bottom Collapsible Operation Log Drawer.
		ui.Show(m.OpLogOpen.Get, func() {
			oplog.Drawer(m.OpLogState)
		})

		// Bottom Collapsible Command Log Drawer.
		ui.Show(m.CmdLogOpen.Get, func() {
			cmdlog.Drawer(m.CmdEntries, m.copyText, func() {
				if m.svc != nil {
					m.svc.CommandLog().Clear()
				}
			}, func() {
				m.CmdLogOpen.Set(false)
			})
		})
	})

	toast.View(m.Toasts)
	divergence.View(m.DivergenceState)
	rebase.View(m.RebaseState)
	hunkpicker.View(m.HunkPicker)
	msgeditor.View(m.MsgEditor)
	mergeeditor.View(m.MergeEditor)
	remotes.View(m.RemotesState)
	askpass.View(m.AskpassState)
	crashreport.View(m.CrashReport)
	command.Palette(m.Palette, m.paletteItems, m.runCommand)
	ui.DynamicOn(i18n.Locale.Get, func(string) {
		cancelLbl := i18n.TPeek("common_cancel")
		ui.AlertDialog(m.immEditDialogOpen, i18n.TPeek("workspace_dialogImmutableTitle"), m.immEditDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogCreateChild"), OnClick: func() {
				m.NewChild(m.immEditTargetCommit)
			}},
		)
		ui.AlertDialog(m.abandonDialogOpen, m.abandonDialogTitle, m.abandonDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogAbandonAction"), Destructive: true, OnClick: func() {
				m.executeAbandon(m.abandonTargetIDs)
			}},
		)
		ui.AlertDialog(m.restoreDialogOpen, i18n.TPeek("workspace_dialogRestoreTitle"), m.restoreDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogRestoreAction"), Destructive: true, OnClick: func() {
				m.executeRestore(m.restoreFromID, m.restoreIntoID)
			}},
		)
		ui.AlertDialog(m.bmMoveDialogOpen, i18n.TPeek("workspace_dialogMoveBookmarkTitle"), m.bmMoveDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogConfirmMove"), OnClick: func() {
				m.MoveBookmark(m.bmMoveName, m.bmMoveTarget)
			}},
		)
		ui.AlertDialog(m.dropDialogOpen, m.dropDialogTitle, m.dropDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogConfirmDropAction"), OnClick: func() {
				m.executeDrop(m.dropSourceIDs, m.dropTargetID, m.dropZone, m.dropAction)
			}},
		)
		ui.AlertDialog(m.opRestoreDialogOpen, i18n.TPeek("workspace_dialogOpRestoreTitle"), m.opRestoreDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogConfirmRestore"), Destructive: true, OnClick: func() {
				m.executeOpRestore(m.opRestoreTargetID)
			}},
		)
		ui.AlertDialog(m.opRevertDialogOpen, i18n.TPeek("workspace_dialogOpRevertTitle"), m.opRevertDialogMsg,
			ui.AlertButton{Label: cancelLbl},
			ui.AlertButton{Label: i18n.TPeek("workspace_dialogConfirmRevert"), Destructive: true, OnClick: func() {
				m.executeOpRevert(m.opRevertTargetID)
			}},
		)
	})
}

// NotifyWarnings surfaces non-fatal Jujutsu warnings emitted on stderr as toasts.
func (m *Model) NotifyWarnings(warnings []jj.WarningKind, stderr string) {
	if len(warnings) == 0 || m.Toasts == nil {
		return
	}
	m.dispatch(func() {
		for _, w := range warnings {
			switch w {
			case jj.WarnBookmarkBackwards:
				m.Toasts.Push(i18n.TPeek("workspace_toastWarnBookmarkBackwards"), toast.SeverityWarn, "", nil)
			case jj.WarnBookmarkConflict:
				m.Toasts.Push(i18n.TPeek("workspace_toastWarnBookmarkConflict"), toast.SeverityWarn, "", nil)
			case jj.WarnNothingToDescribe:
				m.Toasts.Push(i18n.TPeek("workspace_toastWarnNothingToDescribe"), toast.SeverityWarn, "", nil)
			case jj.WarnConcurrentOp:
				m.Toasts.Push(i18n.TPeek("workspace_toastWarnConcurrentOp"), toast.SeverityWarn, "", nil)
			}
		}
	})
}

// NotifyStale surfaces an ErrStaleWorkingCopy warning banner inside the workspace view.
func (m *Model) NotifyStale(stale bool, msg string) {
	m.dispatch(func() {
		if stale {
			if strings.TrimSpace(msg) == "" {
				msg = i18n.TPeek("workspace_staleDefault")
			}
			m.StaleWarning.Set(msg)
		} else {
			m.StaleWarning.Set("")
		}
	})
}

// NotifyWatchWarning surfaces a watcher degraded banner inside the workspace view.
func (m *Model) NotifyWatchWarning(msg string) {
	m.dispatch(func() {
		m.WatchWarning.Set(msg)
	})
}

// NotifySnapshotWarning surfaces a >1 MiB snapshot refusal warning banner.
func (m *Model) NotifySnapshotWarning(msg string) {
	m.dispatch(func() {
		m.SnapshotWarning.Set(msg)
	})
}

// NotifyRepoChanged triggers an asynchronous log and selected revision reload.
func (m *Model) NotifyRepoChanged() {
	m.dispatch(func() {
		m.Refresh()
	})
}

// ApplyRevset updates the active revset and restarts log streaming.
func (m *Model) ApplyRevset(rev string) {
	trimmed := strings.TrimSpace(rev)
	if trimmed == "" {
		trimmed = "default"
	}
	m.ActiveRevset.Set(trimmed)
	m.LogLimit.Set(defaultLogLimit)
	if m.prefs != nil && trimmed != "default" {
		_ = m.prefs.AddRevsetHistory(trimmed)
	}
	m.startLogStream()
}

// Refresh reloads repo metadata, streamed commits, and the active revision diff.
func (m *Model) Refresh() {
	if m.svc == nil {
		return
	}
	go func() {
		changed, _ := m.svc.RefreshMetadata(context.Background())
		if changed {
			m.dispatch(func() {
				if cid := m.SelectedCommitID.Peek(); cid != "" {
					m.loadRevision(cid)
				}
			})
		}
	}()
	m.startLogStream()
	m.RefreshBookmarks()
	if cid := m.SelectedCommitID.Peek(); cid != "" {
		m.loadRevision(cid)
	}
}

// SnapshotOnFocus triggers an explicit snapshot when the window regains focus
// and the workspace watcher degraded to focus-regained mode.
func (m *Model) SnapshotOnFocus() {
	if m.svc == nil || !m.svc.WorkspaceWatchDegraded() || m.svc.IsStale() {
		return
	}
	go func() {
		if err := m.svc.SnapshotIfClean(context.Background()); err == nil {
			m.NotifyRepoChanged()
		}
	}()
}

// ActivatedCommit returns the signal holding the most recently activated commit ID.
func (m *Model) ActivatedCommit() *ui.Signal[string] {
	return m.activated
}

// LoadMore widens the log limit when approaching the bottom of the virtual list.
func (m *Model) LoadMore(last int) {
	cur := m.LogLimit.Peek()
	if m.LoadingLog.Peek() || !m.HasMore || len(m.RawRows.Peek()) < cur {
		return
	}
	_ = last
	m.LogLimit.Set(cur + logPageStep)
	m.startLogStream()
}

// ToggleDiffLayout switches between unified and split DiffView modes and persists the choice.
func (m *Model) ToggleDiffLayout() {
	if m.DiffLayout.Peek() == editor.DiffSplit {
		m.DiffLayout.Set(editor.DiffUnified)
		if m.prefs != nil {
			_ = m.prefs.SetDiffLayout("unified")
		}
	} else {
		m.DiffLayout.Set(editor.DiffSplit)
		if m.prefs != nil {
			_ = m.prefs.SetDiffLayout("split")
		}
	}
}

// ToggleCmdLog shows or hides the Command Log drawer.
func (m *Model) ToggleCmdLog() {
	m.CmdLogOpen.Set(!m.CmdLogOpen.Peek())
}

// ToggleRawGraph toggles overlaying raw jj graph text next to the painted lanes.
func (m *Model) ToggleRawGraph() {
	next := !m.ShowRawGraph.Peek()
	m.ShowRawGraph.Set(next)
	if m.prefs != nil {
		_ = m.prefs.SetShowRawGraph(next)
	}
	m.rebuildLogItems()
}

// ToggleGitRemote toggles showing colocated @git remote bookmark pills.
func (m *Model) ToggleGitRemote() {
	next := !m.ShowGitRemote.Peek()
	m.ShowGitRemote.Set(next)
	if m.prefs != nil {
		_ = m.prefs.SetShowGitRemote(next)
	}
	m.rebuildLogItems()
}

// ReloadPreferences applies updated AppPrefs (diff layout, context lines,
// presets, auto-snapshot, and keymap overrides) live to the open workspace.
func (m *Model) ReloadPreferences() {
	if m == nil || m.prefs == nil {
		return
	}
	if m.prefs.DiffLayout() == "split" {
		m.DiffLayout.Set(editor.DiffSplit)
	} else {
		m.DiffLayout.Set(editor.DiffUnified)
	}
	if m.DiffContext != nil {
		m.DiffContext.Set(m.prefs.DiffContextLines())
	}
	if m.RevsetPresets != nil {
		m.RevsetPresets.Set(m.prefs.RevsetPresets())
	}
	if m.svc != nil {
		m.svc.SetAutoSnapshot(m.prefs.AutoSnapshot())
	}
	if m.Keymap != nil {
		m.Keymap.ApplyOverrides(m.prefs.Keymap())
	}
	if m.KeymapVersion != nil {
		m.KeymapVersion.Update(func(v int) int { return v + 1 })
	}
}

// JumpToConflict selects the next (dir > 0) or previous (dir < 0) conflicted revision.
func (m *Model) JumpToConflict(dir int) {
	rows := m.RawRows.Peek()
	if len(rows) == 0 {
		return
	}
	step := 1
	if dir < 0 {
		step = -1
	}
	curID := m.SelectedCommitID.Peek()
	startIdx := -1
	for i, r := range rows {
		if r.CommitID == curID {
			startIdx = i
			break
		}
	}
	if startIdx < 0 {
		if step > 0 {
			startIdx = -1
		} else {
			startIdx = len(rows)
		}
	}
	for offset := 1; offset <= len(rows); offset++ {
		idx := ((startIdx+step*offset)%len(rows) + len(rows)) % len(rows)
		if rows[idx].Conflict {
			m.SelectedCommitID.Set(rows[idx].CommitID)
			return
		}
	}
}

// CheckForUpdates queries the configured updater.Manager if enabled.
func (m *Model) CheckForUpdates(manual bool) {
	if m == nil || m.Updater == nil || !m.Updater.Enabled() {
		return
	}
	if manual && m.UpdateErr != nil {
		m.UpdateErr.Set("")
	}
	m.Updater.CheckAsync(m.ctx, manual, func(up *updater.AvailableUpdate, err error) {
		m.dispatch(func() {
			if err != nil {
				if manual && m.UpdateErr != nil {
					m.UpdateErr.Set(i18n.TfPeek("updater_checkFailed", map[string]any{"error": err.Error()}))
				}
				return
			}
			if m.UpdateErr != nil {
				m.UpdateErr.Set("")
			}
			if up == nil {
				if manual && m.Toasts != nil {
					m.Toasts.Push(i18n.TPeek("updater_upToDate"), toast.SeverityInfo, "", nil)
				}
				return
			}
			m.pendingUpdateMu.Lock()
			m.pendingUpdate = up
			m.pendingUpdateMu.Unlock()
			if m.UpdateAvail != nil {
				m.UpdateAvail.Set(up.Version)
			}
		})
	})
}

// InstallPendingUpdate downloads, verifies, and applies the staged update archive.
func (m *Model) InstallPendingUpdate() {
	if m == nil || m.Updater == nil || !m.Updater.Enabled() {
		return
	}
	m.pendingUpdateMu.Lock()
	up := m.pendingUpdate
	m.pendingUpdateMu.Unlock()
	if up == nil || up.Install == nil {
		return
	}
	if m.UpdateErr != nil {
		m.UpdateErr.Set("")
	}
	if m.UpdateDownloading != nil {
		m.UpdateDownloading.Set(true)
	}
	go func() {
		err := up.Install(m.ctx, nil)
		m.dispatch(func() {
			if m.UpdateDownloading != nil {
				m.UpdateDownloading.Set(false)
			}
			if err != nil {
				if m.UpdateErr != nil {
					m.UpdateErr.Set(i18n.TfPeek("updater_installFailed", map[string]any{"error": err.Error()}))
				}
				return
			}
			if m.UpdateAvail != nil {
				m.UpdateAvail.Set("")
			}
			if m.UpdateReady != nil {
				m.UpdateReady.Set(up.Version)
			}
		})
	}()
}

// DismissUpdateBanner hides any active update notification or error banner.
func (m *Model) DismissUpdateBanner() {
	if m == nil {
		return
	}
	if m.UpdateAvail != nil {
		m.UpdateAvail.Set("")
	}
	if m.UpdateReady != nil {
		m.UpdateReady.Set("")
	}
	if m.UpdateErr != nil {
		m.UpdateErr.Set("")
	}
}

// RelaunchApp relaunches jj-cliente to apply an installed update.
func (m *Model) RelaunchApp() {
	if m != nil && m.Updater != nil {
		m.Updater.Relaunch()
	}
}

// CompareWithWorkingCopy diffs commitID against the current working-copy revision (@).
func (m *Model) CompareWithWorkingCopy(commitID string) {
	if m.svc == nil || strings.TrimSpace(commitID) == "" {
		return
	}
	m.CompareFrom.Set(commitID)
	m.CompareTo.Set("@")
	m.svc.CompareRevisions(commitID, "@", func(_ uint64, files []repo.FileDiff, err error) {
		m.dispatch(func() {
			if err != nil {
				m.RevError.Set(err.Error())
				return
			}
			m.CompareFiles.Set(files)
			if len(files) > 0 {
				m.SelectedFile.Set(files[0].DisplayPath())
			} else {
				m.SelectedFile.Set("")
			}
		})
	})
}

// ClearCompare exits compare mode back to single-revision diff inspection.
func (m *Model) ClearCompare() {
	m.CompareFrom.Set("")
	m.CompareTo.Set("")
	m.CompareFiles.Set(nil)
	if b := m.Revision.Peek(); b != nil && len(b.Files) > 0 {
		m.SelectedFile.Set(b.Files[0].DisplayPath())
	} else {
		m.SelectedFile.Set("")
	}
}

// RunWriteOp submits op through the per-repo write queue, shows error or undoable
// completion toasts, refreshes repository views on success, and invokes onSuccess.
func (m *Model) RunWriteOp(op repo.WriteOp, onSuccess func(repo.WriteResult)) {
	if m.svc == nil {
		return
	}
	if m.isReadOnlyState() {
		if m.Toasts != nil {
			m.Toasts.Push(i18n.TPeek("workspace_toastReadOnlyAtOp"), toast.SeverityWarn, "", nil)
		}
		return
	}
	ch := m.svc.Submit(context.Background(), op)
	go func() {
		res := <-ch
		m.dispatch(func() {
			if res.Err != nil {
				if m.Toasts != nil {
					m.Toasts.Push(res.Err.Error(), toast.SeverityError, "", nil)
				}
				return
			}
			if op.Undoable && op.Label != "" && m.Toasts != nil {
				m.Toasts.Push(i18n.TfPeek("workspace_toastCompleted", map[string]any{"label": op.Label}), toast.SeverityInfo, i18n.TPeek("workspace_undo"), func() {
					m.Undo()
				})
			}
			if onSuccess != nil {
				onSuccess(res)
			}
			m.Refresh()
			if m.OpLogOpen != nil && m.OpLogOpen.Peek() {
				m.RefreshOpLog()
			}
		})
	}()
}

// RunInteractiveTool submits an interactive write op to the bridge-backed write queue,
// dispatches Hunk Picker / MsgEditor / MergeEditor requests on the UI thread, and reports the
// completed or cancelled outcome via Toasts and onSuccess.
func (m *Model) RunInteractiveTool(label, title, subtitle string, op repo.WriteOp, onSuccess func(repo.WriteResult)) {
	if m.svc == nil {
		return
	}
	if m.isReadOnlyState() {
		if m.Toasts != nil {
			m.Toasts.Push(i18n.TPeek("workspace_toastReadOnlyAtOp"), toast.SeverityWarn, "", nil)
		}
		return
	}
	resCh := m.submitInteractiveAsync(title, subtitle, op)
	go func() {
		res := <-resCh
		m.dispatch(func() {
			if res.Err != nil {
				errText := res.Err.Error()
				stderrText := string(res.Res.Stderr)
				if strings.Contains(errText, "cancelled by user") || strings.Contains(stderrText, "cancelled by user") {
					if m.Toasts != nil && label != "" {
						m.Toasts.Push(i18n.TfPeek("workspace_toastCancelled", map[string]any{"label": label}), toast.SeverityInfo, "", nil)
					}
					return
				}
				if m.Toasts != nil {
					m.Toasts.Push(errText, toast.SeverityError, "", nil)
				}
				return
			}
			if op.Undoable && op.Label != "" && m.Toasts != nil {
				m.Toasts.Push(i18n.TfPeek("workspace_toastCompleted", map[string]any{"label": op.Label}), toast.SeverityInfo, i18n.TPeek("workspace_undo"), func() {
					m.Undo()
				})
			}
			if onSuccess != nil {
				onSuccess(res)
			}
			m.Refresh()
			if m.OpLogOpen != nil && m.OpLogOpen.Peek() {
				m.RefreshOpLog()
			}
		})
	}()
}

func (m *Model) submitInteractiveAsync(title, subtitle string, op repo.WriteOp) <-chan repo.WriteResult {
	ctx := m.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return m.svc.SubmitInteractive(ctx, op, func(hctx context.Context, req bridge.Request) bridge.Response {
		switch req.Kind {
		case "diffedit":
			if len(req.Args) < 2 {
				return bridge.Response{OK: false, Error: "diffedit requires left and right directories"}
			}
		case "merge":
			if len(req.Args) < 4 {
				return bridge.Response{OK: false, Error: "merge requires base, left, right, and output paths"}
			}
		case "editor":
			if len(req.Args) < 1 {
				return bridge.Response{OK: false, Error: "editor requires target file path"}
			}
		default:
			return bridge.Response{OK: false, Error: "unsupported interactive tool: " + req.Kind}
		}

		respCh := make(chan bridge.Response, 1)
		var sendOnce sync.Once
		sendResp := func(r bridge.Response) {
			sendOnce.Do(func() {
				respCh <- r
			})
		}
		m.dispatch(func() {
			if hctx.Err() != nil {
				sendResp(bridge.Response{OK: false, Error: "bridge cancelled"})
				return
			}
			switch req.Kind {
			case "diffedit":
				if m.HunkPicker == nil {
					sendResp(bridge.Response{OK: false, Error: "hunk picker unavailable"})
					return
				}
				outputDir := req.Args[1]
				if len(req.Args) >= 3 && strings.TrimSpace(req.Args[2]) != "" {
					outputDir = req.Args[2]
				}
				if err := m.HunkPicker.LoadWithOutput(title, subtitle, req.Args[0], req.Args[1], outputDir); err != nil {
					sendResp(bridge.Response{OK: false, Error: err.Error()})
					return
				}
				m.HunkPicker.OnApply = func() error {
					sendResp(bridge.Response{OK: true})
					return nil
				}
				m.HunkPicker.OnCancel = func() {
					sendResp(bridge.Response{OK: false, Error: "cancelled by user"})
				}
			case "merge":
				if m.MergeEditor == nil {
					sendResp(bridge.Response{OK: false, Error: "merge editor unavailable"})
					return
				}
				if err := m.MergeEditor.LoadMerge(title, subtitle, req.Args[0], req.Args[1], req.Args[2], req.Args[3]); err != nil {
					sendResp(bridge.Response{OK: false, Error: err.Error()})
					return
				}
				m.MergeEditor.OnSave = func() error {
					sendResp(bridge.Response{OK: true})
					return nil
				}
				m.MergeEditor.OnCancel = func() {
					sendResp(bridge.Response{OK: false, Error: "cancelled by user"})
				}
			case "editor":
				raw, err := os.ReadFile(req.Args[0])
				if err != nil {
					sendResp(bridge.Response{OK: false, Error: err.Error()})
					return
				}
				if parsed, _ := conflicts.Parse(raw); parsed.HasConflicts() {
					if m.MergeEditor == nil {
						sendResp(bridge.Response{OK: false, Error: "merge editor unavailable"})
						return
					}
					if err := m.MergeEditor.LoadConflictFile(title, subtitle, req.Args[0]); err != nil {
						sendResp(bridge.Response{OK: false, Error: err.Error()})
						return
					}
					m.MergeEditor.OnSave = func() error {
						sendResp(bridge.Response{OK: true})
						return nil
					}
					m.MergeEditor.OnCancel = func() {
						sendResp(bridge.Response{OK: false, Error: "cancelled by user"})
					}
					return
				}
				if m.MsgEditor == nil {
					sendResp(bridge.Response{OK: false, Error: "message editor unavailable"})
					return
				}
				if err := m.MsgEditor.Load(title, "Edit commit description(s)", req.Args[0]); err != nil {
					sendResp(bridge.Response{OK: false, Error: err.Error()})
					return
				}
				m.MsgEditor.OnSave = func() error {
					sendResp(bridge.Response{OK: true})
					return nil
				}
				m.MsgEditor.OnCancel = func() {
					sendResp(bridge.Response{OK: false, Error: "cancelled by user"})
				}
			}
		})
		select {
		case resp := <-respCh:
			return resp
		case <-hctx.Done():
			m.dispatch(func() {
				if m.HunkPicker != nil {
					m.HunkPicker.Close()
				}
				if m.MsgEditor != nil {
					m.MsgEditor.Close()
				}
				if m.MergeEditor != nil {
					m.MergeEditor.Close()
				}
			})
			return bridge.Response{OK: false, Error: "bridge cancelled"}
		}
	})
}

// SplitRevision runs `jj split -r <id> --tool jj-cliente` via Hunk Picker.
func (m *Model) SplitRevision(row jj.LogRow, msg string) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable {
		return
	}
	m.RunInteractiveTool(
		"Split",
		"Split Revision",
		"Checked files/hunks stay in the first commit; unchecked move to the second",
		repo.WriteOp{
			Label:    "Split",
			Args:     jj.SplitArgs(row.CommitID, msg, false),
			Undoable: true,
		},
		func(_ repo.WriteResult) {
			m.pendingWCSelect = row.WC
			m.staleCommitID = row.CommitID
			if row.WC {
				m.selectedChangeID = ""
			}
		},
	)
}

// SquashInteractive runs `jj squash -r <id> -u --tool jj-cliente` via Hunk Picker.
func (m *Model) SquashInteractive(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable || len(row.Parents) == 0 {
		return
	}
	m.RunInteractiveTool(
		"Squash",
		"Squash Interactively",
		"Checked files/hunks move into parent",
		repo.WriteOp{
			Label:    "Squash interactively",
			Args:     jj.SquashInteractiveArgs([]string{row.CommitID}, "", "", true, false),
			Undoable: true,
		},
		func(_ repo.WriteResult) {
			m.pendingWCSelect = row.WC
			m.staleCommitID = row.CommitID
			if row.WC {
				m.selectedChangeID = ""
			}
		},
	)
}

// RestoreInteractive runs `jj restore -c <id> --tool jj-cliente` via Hunk Picker.
func (m *Model) RestoreInteractive(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable || len(row.Parents) == 0 {
		return
	}
	m.RunInteractiveTool(
		"Restore",
		"Restore Interactively",
		"Checked files/hunks are restored to parent; uncheck to keep current changes",
		repo.WriteOp{
			Label:    "Restore interactively",
			Args:     jj.RestoreInteractiveArgs("", "", row.CommitID),
			Undoable: true,
		},
		func(_ repo.WriteResult) {
			m.pendingWCSelect = row.WC
			m.staleCommitID = row.CommitID
		},
	)
}

// DiffEditRevision runs `jj diffedit -r <id> --tool jj-cliente` via Hunk Picker.
func (m *Model) DiffEditRevision(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable {
		return
	}
	m.RunInteractiveTool(
		"Diff edit",
		"Diff Edit Revision",
		"Edit or revert hunks in this revision",
		repo.WriteOp{
			Label:    "Diff edit",
			Args:     jj.DiffEditArgs(row.CommitID),
			Undoable: true,
		},
		func(_ repo.WriteResult) {
			m.pendingWCSelect = row.WC
			m.staleCommitID = row.CommitID
		},
	)
}

func (m *Model) stableResolveRev(rev string) (targetRev string, isWC bool) {
	if rev == "" || rev == "@" {
		return "@", true
	}
	for _, r := range m.RawRows.Peek() {
		if r.CommitID == rev || r.ChangeID == rev {
			if r.WC {
				return "@", true
			}
			if !r.Divergent && r.ChangeID != "" {
				return r.ChangeID, false
			}
			return rev, false
		}
	}
	if b := m.Revision.Peek(); b != nil && (b.Details.CommitID == rev || b.Details.ChangeID == rev) {
		if b.Details.WC {
			return "@", true
		}
		if !b.Details.Divergent && b.Details.ChangeID != "" {
			return b.Details.ChangeID, false
		}
	}
	return rev, false
}

// ResolveFile resolves a single conflicted file via `jj resolve`, choosing
// `:editor` for 3+ sided conflicts and `jj-cliente` otherwise.
func (m *Model) ResolveFile(rev string, file repo.FileDiff) {
	if file.DisplayPath() == "" {
		return
	}
	m.ResolveFiles(rev, []repo.FileDiff{file})
}

// ResolveFiles resolves each file in its own sequential `jj resolve`
// invocation, handling unchanged outputs as notices and partial batch cancels.
func (m *Model) ResolveFiles(rev string, files []repo.FileDiff) {
	if m.svc == nil || len(files) == 0 {
		return
	}
	targetRev, isWC := m.stableResolveRev(rev)
	queue := append([]repo.FileDiff(nil), files...)

	go func() {
		resolvedCount := 0
		unchangedCount := 0
		total := len(queue)

		for _, f := range queue {
			if m.ctx != nil && m.ctx.Err() != nil {
				return
			}
			path := f.DisplayPath()
			if path == "" {
				continue
			}
			tool := "jj-cliente"
			if f.Meta.ConflictSides >= 3 {
				tool = ":editor"
			}
			res := <-m.submitInteractiveAsync(
				"Resolve Conflict",
				fmt.Sprintf("%s (%s)", path, tool),
				repo.WriteOp{
					Label:    "Resolve " + path,
					Args:     jj.ResolveArgs(targetRev, tool, path),
					Undoable: true,
				},
			)
			if res.Err != nil {
				errText := res.Err.Error()
				stderrText := string(res.Res.Stderr)
				var cliErr *jj.CLIError
				errors.As(res.Err, &cliErr)

				if (cliErr != nil && cliErr.Kind == jj.ErrUnchangedResolveOutput) ||
					strings.Contains(strings.ToLower(errText+stderrText), "output file is either unchanged or empty") {
					unchangedCount++
					p := path
					m.dispatch(func() {
						if m.Toasts != nil {
							m.Toasts.Push("No changes written for "+p+" — conflict kept", toast.SeverityWarn, "", nil)
						}
					})
					continue
				}

				if strings.Contains(errText, "cancelled by user") ||
					strings.Contains(stderrText, "cancelled by user") ||
					(cliErr != nil && cliErr.Kind == jj.ErrPartialResolveCancel) {
					rc := resolvedCount
					m.dispatch(func() {
						if rc > 0 {
							m.pendingWCSelect = isWC
							if isWC {
								m.selectedChangeID = ""
							}
							if m.Toasts != nil {
								m.Toasts.Push(
									fmt.Sprintf("Resolved %d of %d files before cancelling", rc, total),
									toast.SeverityWarn,
									"Undo",
									func() { m.Undo() },
								)
							}
							m.Refresh()
							return
						}
						if m.Toasts != nil {
							m.Toasts.Push("Resolve cancelled", toast.SeverityInfo, "", nil)
						}
					})
					return
				}

				m.dispatch(func() {
					if m.Toasts != nil {
						m.Toasts.Push(errText, toast.SeverityError, "", nil)
					}
					if resolvedCount > 0 {
						m.Refresh()
					}
				})
				return
			}
			resolvedCount++
		}

		m.dispatch(func() {
			if resolvedCount > 0 {
				m.pendingWCSelect = isWC
				if isWC {
					m.selectedChangeID = ""
				}
				if m.Toasts != nil {
					msg := "Resolved conflict"
					if total == 1 {
						msg = "Resolved " + queue[0].DisplayPath()
					} else {
						msg = fmt.Sprintf("Resolved %d conflicts", resolvedCount)
					}
					m.Toasts.Push(msg, toast.SeverityInfo, "Undo", func() {
						m.Undo()
					})
				}
				m.Refresh()
			} else if unchangedCount > 0 {
				m.Refresh()
			}
		})
	}()
}

// ResolveConflictsForRow resolves all conflicted files belonging to row sequentially.
func (m *Model) ResolveConflictsForRow(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable || !row.Conflict {
		return
	}
	if b := m.Revision.Peek(); b != nil && b.Details.CommitID == row.CommitID {
		var conflicted []repo.FileDiff
		for _, f := range b.Files {
			if f.Meta.Conflict {
				conflicted = append(conflicted, f)
			}
		}
		if len(conflicted) > 0 {
			m.ResolveFiles(row.CommitID, conflicted)
			return
		}
	}
	m.svc.LoadRevision(row.CommitID, func(_ uint64, bundle repo.RevisionBundle, err error) {
		if err != nil {
			m.dispatch(func() {
				if m.Toasts != nil {
					m.Toasts.Push(err.Error(), toast.SeverityError, "", nil)
				}
			})
			return
		}
		var conflicted []repo.FileDiff
		for _, f := range bundle.Files {
			if f.Meta.Conflict {
				conflicted = append(conflicted, f)
			}
		}
		if len(conflicted) == 0 {
			m.dispatch(func() {
				if m.Toasts != nil {
					m.Toasts.Push("No conflicted files found in revision", toast.SeverityInfo, "", nil)
				}
			})
			return
		}
		m.dispatch(func() {
			m.ResolveFiles(row.CommitID, conflicted)
		})
	})
}

func (m *Model) selectedLogRow() (jj.LogRow, bool) {
	cid := m.SelectedCommitID.Peek()
	if cid == "" {
		return jj.LogRow{}, false
	}
	for _, r := range m.RawRows.Peek() {
		if r.CommitID == cid {
			return r, true
		}
	}
	return jj.LogRow{}, false
}

// UpdateStaleWorkingCopy runs `jj workspace update-stale` (allowed while stale)
// and clears the stale warning banner upon success.
func (m *Model) UpdateStaleWorkingCopy() {
	if m.svc == nil {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:      "Update stale working copy",
		Args:       jj.WorkspaceUpdateStaleArgs(),
		AllowStale: true,
		Undoable:   true,
	}, func(_ repo.WriteResult) {
		m.svc.ClearStale()
		m.StaleWarning.Set("")
	})
}

// DescribeRevision saves text verbatim via `jj describe -r <commitID> --stdin`.
func (m *Model) DescribeRevision(commitID, text string) {
	if m.svc == nil || commitID == "" {
		return
	}
	changeID := ""
	if m.DescribeState != nil && m.DescribeState.ActiveCommitID() == commitID {
		changeID = m.DescribeState.ActiveChangeID()
	} else if b := m.Revision.Peek(); b != nil && b.Details.CommitID == commitID {
		changeID = b.Details.ChangeID
	}
	op := repo.WriteOp{
		Label:    "Describe",
		Args:     jj.DescribeStdinArgs(commitID),
		Stdin:    []byte(text),
		HasStdin: true,
		Undoable: true,
	}
	m.RunWriteOp(op, func(_ repo.WriteResult) {
		m.staleCommitID = commitID
		if m.DescribeState != nil && changeID != "" {
			m.DescribeState.MarkSaved(changeID, text)
		}
	})
}

// CommitWorkingCopy commits `@` with msg via `jj commit -m <msg>`.
func (m *Model) CommitWorkingCopy(msg string) {
	if m.svc == nil {
		return
	}
	changeID := ""
	if m.DescribeState != nil {
		changeID = m.DescribeState.ActiveChangeID()
	} else if b := m.Revision.Peek(); b != nil && b.Details.WC {
		changeID = b.Details.ChangeID
	}
	op := repo.WriteOp{
		Label:    "Commit",
		Args:     jj.CommitArgs(msg),
		Undoable: true,
	}
	m.RunWriteOp(op, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
		if b := m.Revision.Peek(); b != nil && b.Details.WC {
			m.staleCommitID = b.Details.CommitID
		}
		if m.DescribeState != nil && changeID != "" {
			m.DescribeState.MarkCommitted(changeID)
		}
	})
}

// NewChild creates a new empty child revision on top of commitID via `jj new -r <id>`.
func (m *Model) NewChild(commitID string) {
	if m.svc == nil || commitID == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "New child",
		Args:     jj.NewArgs([]string{commitID}, nil, nil, "", false),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
	})
}

// NewMerge creates a merge child revision with multiple parents via `jj new -r A -r B`.
func (m *Model) NewMerge(commitIDs []string) {
	if m.svc == nil || len(commitIDs) < 2 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "New merge",
		Args:     jj.NewArgs(commitIDs, nil, nil, "", false),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
	})
}

// NewAfter creates a new revision inserted after commitID via `jj new -A <id>`.
func (m *Model) NewAfter(commitID string) {
	if m.svc == nil || commitID == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "New after",
		Args:     jj.NewArgs(nil, []string{commitID}, nil, "", false),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
	})
}

// NewBefore creates a new revision inserted before commitID via `jj new -B <id>`.
func (m *Model) NewBefore(commitID string) {
	if m.svc == nil || commitID == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "New before",
		Args:     jj.NewArgs(nil, nil, []string{commitID}, "", false),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
	})
}

// EditRevision runs `jj edit -r <id>`, or opens a confirmation dialog offering
// `jj new` when the target revision is immutable.
func (m *Model) EditRevision(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() {
		return
	}
	if row.Immutable {
		short := row.ChangeShort.Prefix + row.ChangeShort.Rest
		if short == "" {
			short = row.CommitID
		}
		m.immEditTargetCommit = row.CommitID
		m.immEditDialogMsg.Set(i18n.TfPeek("workspace_immEditMsg", map[string]any{"rev": short}))
		m.immEditDialogOpen.Set(true)
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Edit",
		Args:     jj.EditArgs(row.CommitID),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = row.ChangeID
	})
}

// AbandonRevisions abandons rows, prompting with a confirmation AlertDialog when
// confirm is true (such as keyboard `a` or multi-revision abandon).
func (m *Model) AbandonRevisions(rows []jj.LogRow, confirm bool) {
	if m.svc == nil || len(rows) == 0 || m.isReadOnlyState() {
		return
	}
	var ids []string
	for _, r := range rows {
		if r.IsRoot() || r.Immutable || r.CommitID == "" {
			return
		}
		ids = append(ids, r.CommitID)
	}
	if len(ids) == 0 {
		return
	}
	if confirm {
		m.abandonTargetIDs = ids
		if len(ids) == 1 {
			short := rows[0].ChangeShort.Prefix + rows[0].ChangeShort.Rest
			if short == "" {
				short = ids[0]
			}
			m.abandonDialogTitle.Set(i18n.TPeek("workspace_dialogAbandonTitle"))
			m.abandonDialogMsg.Set(i18n.TfPeek("workspace_abandonSingleMsg", map[string]any{"rev": short}))
		} else {
			m.abandonDialogTitle.Set(i18n.TfPeek("workspace_abandonMultipleTitle", map[string]any{"count": len(ids)}))
			m.abandonDialogMsg.Set(i18n.TfPeek("workspace_abandonMultipleMsg", map[string]any{"count": len(ids)}))
		}
		m.abandonDialogOpen.Set(true)
		return
	}
	m.executeAbandon(ids)
}

func (m *Model) executeAbandon(commitIDs []string) {
	if m.svc == nil || len(commitIDs) == 0 {
		return
	}
	label := "Abandon"
	if len(commitIDs) > 1 {
		label = fmt.Sprintf("Abandon %d revisions", len(commitIDs))
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    label,
		Args:     jj.AbandonArgs(commitIDs...),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		curSel := m.SelectedCommitID.Peek()
		for _, id := range commitIDs {
			m.SelectedSet.Delete(id)
			if id == curSel {
				m.selectedChangeID = ""
				m.staleCommitID = id
			}
		}
	})
}

// DuplicateRevisions duplicates commitIDs via `jj duplicate -r ...`.
func (m *Model) DuplicateRevisions(commitIDs []string) {
	if m.svc == nil || len(commitIDs) == 0 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Duplicate",
		Args:     jj.DuplicateArgs(commitIDs, nil, nil, nil),
		Undoable: true,
	}, nil)
}

// RevertRevisions applies the reverse of commitIDs onto `@` via `jj revert -r ... -o @`.
func (m *Model) RevertRevisions(commitIDs []string) {
	if m.svc == nil || len(commitIDs) == 0 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Revert",
		Args:     jj.RevertArgs(commitIDs, []string{"@"}, nil, nil),
		Undoable: true,
	}, nil)
}

// RestoreFromParent prompts for confirmation before restoring row from its first parent.
func (m *Model) RestoreFromParent(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable || len(row.Parents) == 0 || m.isReadOnlyState() {
		return
	}
	short := row.ChangeShort.Prefix + row.ChangeShort.Rest
	if short == "" {
		short = row.CommitID
	}
	m.restoreFromID = row.Parents[0]
	m.restoreIntoID = row.CommitID
	m.restoreDialogMsg.Set(i18n.TfPeek("workspace_restoreMsg", map[string]any{"rev": short}))
	m.restoreDialogOpen.Set(true)
}

func (m *Model) executeRestore(from, into string) {
	if m.svc == nil || from == "" || into == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Restore from parent",
		Args:     jj.RestoreArgs(from, into),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.staleCommitID = into
	})
}

// ParallelizeRevisions runs `jj parallelize -r ...` on commitIDs.
func (m *Model) ParallelizeRevisions(commitIDs []string) {
	if m.svc == nil || len(commitIDs) < 2 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Parallelize",
		Args:     jj.ParallelizeArgs(commitIDs...),
		Undoable: true,
	}, nil)
}

// SimplifyParents runs `jj simplify-parents -r ...` on commitIDs.
func (m *Model) SimplifyParents(commitIDs []string) {
	if m.svc == nil || len(commitIDs) == 0 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Simplify parents",
		Args:     jj.SimplifyParentsArgs(commitIDs...),
		Undoable: true,
	}, nil)
}

// SquashIntoParent squashes row into its parent via `jj squash -r <id>`.
func (m *Model) SquashIntoParent(row jj.LogRow) {
	if m.svc == nil || row.CommitID == "" || row.IsRoot() || row.Immutable || len(row.Parents) == 0 {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Squash into parent",
		Args:     jj.SquashArgs([]string{row.CommitID}, "", "", true, false),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = row.WC
		m.staleCommitID = row.CommitID
		if row.WC {
			m.selectedChangeID = ""
		}
	})
}

// OpenRebase populates destination candidates and opens the Rebase modal for commitIDs.
func (m *Model) OpenRebase(commitIDs []string) {
	if m.svc == nil || m.RebaseState == nil || len(commitIDs) == 0 || m.isReadOnlyState() {
		return
	}
	selected := make(map[string]bool, len(commitIDs))
	for _, id := range commitIDs {
		selected[id] = true
	}
	var candidates []rebase.Candidate
	for _, row := range m.RawRows.Peek() {
		if row.IsRoot() || selected[row.CommitID] {
			continue
		}
		shortID := row.ChangeShort.Prefix + row.ChangeShort.Rest
		if shortID == "" {
			shortID = row.CommitID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
		}
		candidates = append(candidates, rebase.Candidate{
			CommitID: row.CommitID,
			ShortID:  shortID,
			Subject:  row.Subject,
		})
		if len(candidates) >= 10 {
			break
		}
	}
	m.RebaseState.ResetForOpen(commitIDs, candidates, "")
	m.requestRebasePreview(jj.RebaseRevision, commitIDs)
}

func (m *Model) isReadOnlyAtOp() bool {
	if m.AtOpID != nil && m.AtOpID.Get() != "" {
		return true
	}
	return m.svc != nil && m.svc.ReadOnlyAtOp()
}

func (m *Model) isReadOnlyState() bool {
	if m.AtOpID != nil && m.AtOpID.Peek() != "" {
		return true
	}
	return m.svc != nil && m.svc.ReadOnlyAtOp()
}

// ToggleOpLog opens or closes the bottom Operation Log drawer.
func (m *Model) ToggleOpLog() {
	if m.OpLogOpen == nil {
		return
	}
	next := !m.OpLogOpen.Peek()
	m.OpLogOpen.Set(next)
	if next {
		m.RefreshOpLog()
	}
}

// RefreshOpLog reloads the repository's operation timeline via `jj op log`.
func (m *Model) RefreshOpLog() {
	if m.svc == nil || m.OpLogState == nil {
		return
	}
	if m.cancelOpList != nil {
		m.cancelOpList()
	}
	m.opLogSeq++
	seq := m.opLogSeq
	m.OpLogState.Loading.Set(true)
	m.OpLogState.ErrMsg.Set("")
	m.cancelOpList = m.svc.ListOps(200, func(ops []jj.OpEntry, err error) {
		m.dispatch(func() {
			if m.opLogSeq != seq || m.OpLogState == nil {
				return
			}
			m.OpLogState.Loading.Set(false)
			if err != nil {
				m.OpLogState.ErrMsg.Set(err.Error())
				return
			}
			m.OpLogState.ErrMsg.Set("")
			m.OpLogState.Ops.Set(ops)
			curSel := m.OpLogState.SelectedOpID.Peek()
			found := false
			for _, op := range ops {
				if op.ID == curSel {
					found = true
					break
				}
			}
			if !found && len(ops) > 0 {
				m.OpLogState.SelectedOpID.Set(ops[0].ID)
				m.loadOpShow(ops[0].ID, m.OpLogState.ShowPatch.Peek())
			}
		})
	})
}

func (m *Model) selectOpEntry(op jj.OpEntry) {
	if m.OpLogState == nil || op.ID == "" {
		return
	}
	m.OpLogState.SelectedOpID.Set(op.ID)
	m.OpLogState.CompareFromOpID.Set("")
	m.OpLogState.DetailMode.Set(oplog.DetailModeShow)
	m.loadOpShow(op.ID, m.OpLogState.ShowPatch.Peek())

	ops := m.OpLogState.Ops.Peek()
	if len(ops) > 0 && op.ID == ops[0].ID {
		m.ExitAtOp()
		return
	}
	m.EnterAtOp(op.ID)
}

func (m *Model) loadOpShow(opID string, patch bool) {
	if m.svc == nil || m.OpLogState == nil || opID == "" {
		return
	}
	if m.cancelOpDetail != nil {
		m.cancelOpDetail()
	}
	m.opDetailSeq++
	seq := m.opDetailSeq
	m.OpLogState.DetailLoading.Set(true)
	m.OpLogState.DetailErr.Set("")
	m.cancelOpDetail = m.svc.OpShow(opID, patch, func(out string, err error) {
		m.dispatch(func() {
			if m.opDetailSeq != seq || m.OpLogState == nil {
				return
			}
			m.OpLogState.DetailLoading.Set(false)
			if err != nil {
				m.OpLogState.DetailErr.Set(err.Error())
				return
			}
			m.OpLogState.DetailErr.Set("")
			m.OpLogState.DetailText.Set(out)
		})
	})
}

func (m *Model) loadOpDiff(fromOp, toOp string, patch bool) {
	if m.svc == nil || m.OpLogState == nil || fromOp == "" || toOp == "" {
		return
	}
	if m.cancelOpDetail != nil {
		m.cancelOpDetail()
	}
	m.opDetailSeq++
	seq := m.opDetailSeq
	m.OpLogState.CompareFromOpID.Set(fromOp)
	m.OpLogState.DetailMode.Set(oplog.DetailModeDiff)
	m.OpLogState.DetailLoading.Set(true)
	m.OpLogState.DetailErr.Set("")
	m.cancelOpDetail = m.svc.OpDiff(fromOp, toOp, patch, func(out string, err error) {
		m.dispatch(func() {
			if m.opDetailSeq != seq || m.OpLogState == nil {
				return
			}
			m.OpLogState.DetailLoading.Set(false)
			if err != nil {
				m.OpLogState.DetailErr.Set(err.Error())
				return
			}
			m.OpLogState.DetailErr.Set("")
			m.OpLogState.DetailText.Set(out)
		})
	})
}

// EnterAtOp switches the workspace into read-only --at-op historical preview mode for opID.
func (m *Model) EnterAtOp(opID string) {
	opID = strings.TrimSpace(opID)
	if m.svc == nil || opID == "" {
		return
	}
	m.svc.SetAtOp(opID)
	m.AtOpID.Set(opID)
	if m.OpLogState != nil {
		m.OpLogState.ActiveAtOpID.Set(opID)
	}
	if m.DescribeState != nil {
		m.DescribeState.BindRevision(m.Revision.Peek(), true)
	}
	m.pendingWCSelect = true
	m.selectedChangeID = ""
	m.SelectedCommitID.Set("")
	m.Refresh()
}

// ExitAtOp returns from --at-op read-only preview back to the live repository head.
func (m *Model) ExitAtOp() {
	if m.svc == nil {
		return
	}
	wasAtOp := m.svc.AtOp() != "" || (m.AtOpID != nil && m.AtOpID.Peek() != "")
	m.svc.SetAtOp("")
	if m.AtOpID != nil {
		m.AtOpID.Set("")
	}
	if m.OpLogState != nil {
		m.OpLogState.ActiveAtOpID.Set("")
	}
	if !wasAtOp {
		return
	}
	if m.DescribeState != nil {
		m.DescribeState.BindRevision(m.Revision.Peek(), false)
	}
	m.pendingWCSelect = true
	m.selectedChangeID = ""
	m.SelectedCommitID.Set("")
	m.Refresh()
}

// ConfirmOpRestore opens an AlertDialog confirming `jj op restore <opID>`.
func (m *Model) ConfirmOpRestore(op jj.OpEntry) {
	if m.svc == nil || op.ID == "" {
		return
	}
	m.opRestoreTargetID = op.ID
	desc := strings.TrimSpace(op.Description)
	if desc == "" {
		desc = i18n.TPeek("oplog_opPlaceholder")
	}
	m.opRestoreDialogMsg.Set(i18n.TfPeek("workspace_opRestoreMsg", map[string]any{"id": oplog.ShortOpID(op.ID), "desc": desc}))
	m.opRestoreDialogOpen.Set(true)
}

func (m *Model) executeOpRestore(opID string) {
	if m.svc == nil || opID == "" {
		return
	}
	m.svc.SetAtOp("")
	if m.AtOpID != nil {
		m.AtOpID.Set("")
	}
	if m.OpLogState != nil {
		m.OpLogState.ActiveAtOpID.Set("")
	}
	m.pendingWCSelect = true
	m.selectedChangeID = ""
	m.RunWriteOp(repo.WriteOp{
		Label:    "Restore op " + oplog.ShortOpID(opID),
		Args:     jj.OpRestoreArgs(opID),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
		m.SelectedCommitID.Set("")
		m.RefreshOpLog()
	})
}

// ConfirmOpRevert opens an AlertDialog confirming `jj op revert <opID>`.
func (m *Model) ConfirmOpRevert(op jj.OpEntry) {
	if m.svc == nil || op.ID == "" {
		return
	}
	m.opRevertTargetID = op.ID
	desc := strings.TrimSpace(op.Description)
	if desc == "" {
		desc = i18n.TPeek("oplog_opPlaceholder")
	}
	m.opRevertDialogMsg.Set(i18n.TfPeek("workspace_opRevertMsg", map[string]any{"id": oplog.ShortOpID(op.ID), "desc": desc}))
	m.opRevertDialogOpen.Set(true)
}

func (m *Model) executeOpRevert(opID string) {
	if m.svc == nil || opID == "" {
		return
	}
	m.svc.SetAtOp("")
	if m.AtOpID != nil {
		m.AtOpID.Set("")
	}
	if m.OpLogState != nil {
		m.OpLogState.ActiveAtOpID.Set("")
	}
	m.pendingWCSelect = true
	m.selectedChangeID = ""
	m.RunWriteOp(repo.WriteOp{
		Label:    "Revert op " + oplog.ShortOpID(opID),
		Args:     jj.OpRevertArgs(opID),
		Undoable: true,
	}, func(_ repo.WriteResult) {
		m.pendingWCSelect = true
		m.selectedChangeID = ""
		m.SelectedCommitID.Set("")
		m.RefreshOpLog()
	})
}

// OpenFetch loads configured remotes/bookmarks and opens the Remotes modal in Fetch mode.
func (m *Model) OpenFetch() {
	m.openRemotes(remotes.ModeFetch)
}

// OpenPush loads configured remotes/bookmarks and opens the Remotes modal in Push mode.
func (m *Model) OpenPush() {
	m.openRemotes(remotes.ModePush)
}

func (m *Model) openRemotes(mode int) {
	if m.svc == nil || m.RemotesState == nil {
		return
	}
	if m.isReadOnlyAtOp() {
		if m.Toasts != nil {
			m.Toasts.Push("Fetch/Push disabled in read-only --at-op mode", toast.SeverityWarn, "", nil)
		}
		return
	}
	var bms []jj.BookmarkRef
	if m.BookmarksState != nil {
		bms = m.BookmarksState.Bookmarks.Peek()
	}
	curRemotes := m.RemotesState.Remotes.Peek()
	if mode == remotes.ModePush {
		m.RemotesState.OpenForPush(curRemotes, bms)
	} else {
		m.RemotesState.OpenForFetch(curRemotes, bms)
	}
	m.reloadRemotesAndBookmarks()
}

func (m *Model) reloadRemotesAndBookmarks() {
	if m.svc == nil || m.RemotesState == nil {
		return
	}
	m.remotesOpenSeq++
	seq := m.remotesOpenSeq
	m.RemotesState.LoadingRemotes.Set(true)
	m.svc.ListRemotes(func(rems []jj.GitRemote, err error) {
		m.dispatch(func() {
			if m.remotesOpenSeq != seq || m.RemotesState == nil {
				return
			}
			m.RemotesState.LoadingRemotes.Set(false)
			if err != nil {
				m.RemotesState.ErrMsg.Set(err.Error())
				return
			}
			m.RemotesState.SetRemotes(rems)
		})
	})
	m.svc.ListBookmarks(func(bms []jj.BookmarkRef, err error) {
		m.dispatch(func() {
			if err != nil {
				return
			}
			if m.BookmarksState != nil {
				m.BookmarksState.SetBookmarks(bms, nil)
			}
			if m.remotesOpenSeq == seq && m.RemotesState != nil {
				m.RemotesState.SetBookmarks(bms)
			}
		})
	})
}

func (m *Model) runRemoteWrite(label string, args []string, onLine func(string), onDone func(repo.WriteResult)) func() {
	if m.svc == nil {
		return func() {}
	}
	baseCtx := m.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	opCtx, cancel := context.WithCancel(baseCtx)
	op := repo.WriteOp{
		Label:          label,
		Args:           args,
		Undoable:       true,
		EnableAskpass:  true,
		SkipToolConfig: true,
	}
	if onLine != nil {
		op.OnStderr = func(line string) {
			redacted := m.svc.Redact(line)
			m.dispatch(func() {
				onLine(redacted)
			})
		}
	}
	session := askpass.NewSession(m.AskpassState, cancel)
	ch := m.svc.SubmitInteractive(opCtx, op, func(hctx context.Context, req bridge.Request) bridge.Response {
		if req.Kind != "askpass" {
			return bridge.Response{OK: false, Error: "unsupported interactive tool during remote op: " + req.Kind}
		}
		return session.Handle(hctx, req, m.dispatch)
	})
	go func() {
		res := <-ch
		if len(res.Res.Stderr) > 0 {
			res.Res.Stderr = []byte(m.svc.Redact(string(res.Res.Stderr)))
		}
		if len(res.Res.Stdout) > 0 {
			res.Res.Stdout = []byte(m.svc.Redact(string(res.Res.Stdout)))
		}
		if res.Err != nil {
			var cliErr *jj.CLIError
			if errors.As(res.Err, &cliErr) {
				cp := *cliErr
				cp.Stderr = m.svc.Redact(cp.Stderr)
				if len(cp.Args) > 0 {
					redArgs := make([]string, len(cp.Args))
					for i, a := range cp.Args {
						redArgs[i] = m.svc.Redact(a)
					}
					cp.Args = redArgs
				}
				res.Err = &cp
			} else if red := m.svc.Redact(res.Err.Error()); red != res.Err.Error() {
				res.Err = errors.New(red)
			}
		}
		m.dispatch(func() {
			cancel()
			if onDone != nil {
				onDone(res)
			}
		})
	}()
	return cancel
}

func (m *Model) selectCommitByPrefix(prefix string) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return
	}
	for _, row := range m.RawRows.Peek() {
		if row.CommitID == prefix || strings.HasPrefix(row.CommitID, prefix) {
			m.SelectedCommitID.Set(row.CommitID)
			return
		}
	}
	m.SelectedCommitID.Set(prefix)
}

func (m *Model) requestRebasePreview(mode jj.RebaseMode, sources []string) {
	if m.svc == nil || m.RebaseState == nil || len(sources) == 0 {
		return
	}
	seq := m.rebasePreviewSeq.Add(1)
	union := strings.Join(sources, " | ")
	if len(sources) > 1 {
		union = "(" + union + ")"
	}

	var primaryRevset, fallbackRevset string
	switch mode {
	case jj.RebaseSource:
		primaryRevset = "(" + union + ")::"
	case jj.RebaseBranch:
		primaryRevset = "roots(immutable_heads()..(" + union + "))::"
		fallbackRevset = "(" + union + ")::"
	default:
		primaryRevset = union
	}

	m.RebaseState.PreviewLoading.Set(true)
	m.RebaseState.PreviewErr.Set("")

	m.svc.CountRevset(primaryRevset, func(count int, err error) {
		if err != nil && fallbackRevset != "" {
			m.svc.CountRevset(fallbackRevset, func(fbCount int, fbErr error) {
				m.dispatch(func() {
					if m.rebasePreviewSeq.Load() != seq {
						return
					}
					m.RebaseState.PreviewLoading.Set(false)
					if fbErr != nil {
						m.RebaseState.PreviewErr.Set(fbErr.Error())
						return
					}
					m.RebaseState.PreviewErr.Set("")
					m.RebaseState.PreviewCount.Set(fbCount)
				})
			})
			return
		}
		m.dispatch(func() {
			if m.rebasePreviewSeq.Load() != seq {
				return
			}
			m.RebaseState.PreviewLoading.Set(false)
			if err != nil {
				m.RebaseState.PreviewErr.Set(err.Error())
				return
			}
			m.RebaseState.PreviewErr.Set("")
			m.RebaseState.PreviewCount.Set(count)
		})
	})
}

// ExecuteRebase runs `jj rebase` for the configured mode, sources, and destination.
func (m *Model) ExecuteRebase(mode jj.RebaseMode, sources []string, destKind int, destRev string, skipEmptied bool) {
	destRev = strings.TrimSpace(destRev)
	if m.svc == nil || len(sources) == 0 || destRev == "" {
		return
	}
	var onto, after, before []string
	switch destKind {
	case rebase.DestAfter:
		after = []string{destRev}
	case rebase.DestBefore:
		before = []string{destRev}
	default:
		onto = []string{destRev}
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Rebase",
		Args:     jj.RebaseArgs(mode, sources, onto, after, before, skipEmptied),
		Undoable: true,
	}, nil)
}

// HandleDropRevisions confirms (when >1 revision or squash) and runs a drag-and-drop rebase or squash.
func (m *Model) HandleDropRevisions(sourceIDs []string, targetCommitID string, zone logview.DropZone, action logview.DropAction) {
	if m.svc == nil || len(sourceIDs) == 0 || targetCommitID == "" || slices.Contains(sourceIDs, targetCommitID) || m.isReadOnlyState() {
		return
	}
	if len(sourceIDs) > 1 || action == logview.DropSquash {
		preview := logview.FormatDropCommand(logview.DragPayload{CommitIDs: sourceIDs}, targetCommitID, "", zone, action)
		title := i18n.TPeek("workspace_confirmRebaseTitle")
		if action == logview.DropSquash {
			title = i18n.TPeek("workspace_confirmSquashTitle")
		}
		m.dropSourceIDs = slices.Clone(sourceIDs)
		m.dropTargetID = targetCommitID
		m.dropZone = zone
		m.dropAction = action
		m.dropDialogTitle.Set(title)
		m.dropDialogMsg.Set(i18n.TfPeek("workspace_confirmRunCmd", map[string]any{"cmd": preview}))
		m.dropDialogOpen.Set(true)
		return
	}
	m.executeDrop(sourceIDs, targetCommitID, zone, action)
}

func (m *Model) executeDrop(sourceIDs []string, targetCommitID string, zone logview.DropZone, action logview.DropAction) {
	if m.svc == nil || len(sourceIDs) == 0 || targetCommitID == "" || slices.Contains(sourceIDs, targetCommitID) {
		return
	}
	if action == logview.DropSquash {
		m.RunWriteOp(repo.WriteOp{
			Label:    "Squash",
			Args:     jj.SquashArgs(sourceIDs, targetCommitID, "", true, false),
			Undoable: true,
		}, nil)
		return
	}
	mode := jj.RebaseRevision
	if action == logview.DropRebaseSource {
		mode = jj.RebaseSource
	}
	var onto, after, before []string
	switch zone {
	case logview.ZoneBefore:
		before = []string{targetCommitID}
	case logview.ZoneAfter:
		after = []string{targetCommitID}
	default:
		onto = []string{targetCommitID}
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Rebase",
		Args:     jj.RebaseArgs(mode, sourceIDs, onto, after, before, false),
		Undoable: true,
	}, nil)
}

// OpenDivergence loads all copies of changeID and opens the divergence triage modal.
func (m *Model) OpenDivergence(changeID, preferredCommitID string) {
	if m.svc == nil || m.DivergenceState == nil || changeID == "" || m.isReadOnlyState() {
		return
	}
	m.divOpenSeq++
	seq := m.divOpenSeq
	m.DivergenceState.ResetForOpen(changeID, preferredCommitID)
	m.svc.LoadDivergentCopies(changeID, func(copies []jj.CommitDetails, err error) {
		m.dispatch(func() {
			if m.divOpenSeq != seq {
				return
			}
			m.DivergenceState.SetCopies(copies, err)
		})
	})
}

// ConvergeChange runs `jj converge -r change_id(<id>) --no-interactive`.
func (m *Model) ConvergeChange(changeID string) {
	if m.svc == nil || changeID == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Converge",
		Args:     jj.ConvergeArgs(changeID),
		Undoable: true,
	}, nil)
}

// RefreshBookmarks asynchronously reloads local and remote bookmarks.
func (m *Model) RefreshBookmarks() {
	if m.svc == nil || m.BookmarksState == nil {
		return
	}
	m.bmSeq++
	seq := m.bmSeq
	m.BookmarksState.Loading.Set(true)
	m.svc.ListBookmarks(func(bms []jj.BookmarkRef, err error) {
		m.dispatch(func() {
			if m.bmSeq != seq {
				return
			}
			m.BookmarksState.SetBookmarks(bms, err)
		})
	})
}

// CreateBookmark creates a bookmark at rev via `jj bookmark create -r <rev> -- <name>`.
func (m *Model) CreateBookmark(name, rev string) {
	if m.svc == nil || name == "" || rev == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Create bookmark " + name,
		Args:     jj.BookmarkCreateArgs(rev, name),
		Undoable: true,
	}, nil)
}

// SetBookmark moves/creates a bookmark at rev via `jj bookmark set -r <rev> -- <name>`.
func (m *Model) SetBookmark(name, rev string) {
	if m.svc == nil || name == "" || rev == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Set bookmark " + name,
		Args:     jj.BookmarkSetArgs(rev, name),
		Undoable: true,
	}, nil)
}

// ConfirmMoveBookmark opens an explicit confirmation dialog before moving name
// to toRev (backwards/sideways moves emit a Jujutsu warning).
func (m *Model) ConfirmMoveBookmark(name, toRev string) {
	if m.svc == nil || name == "" || toRev == "" || m.isReadOnlyState() {
		return
	}
	short := toRev
	if len(short) > 8 {
		short = short[:8]
	}
	m.bmMoveName = name
	m.bmMoveTarget = toRev
	m.bmMoveDialogMsg.Set(i18n.TfPeek("workspace_bmMoveMsg", map[string]any{"name": name, "rev": short}))
	m.bmMoveDialogOpen.Set(true)
}

// MoveBookmark moves an existing bookmark via `jj bookmark move -t <toRev> -- <name>`.
func (m *Model) MoveBookmark(name, toRev string) {
	if m.svc == nil || name == "" || toRev == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Move bookmark " + name,
		Args:     jj.BookmarkMoveArgs("", toRev, name),
		Undoable: true,
	}, nil)
}

// RenameBookmark renames oldName to newName via `jj bookmark rename -- <old> <new>`.
func (m *Model) RenameBookmark(oldName, newName string) {
	if m.svc == nil || oldName == "" || newName == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Rename bookmark " + oldName,
		Args:     jj.BookmarkRenameArgs(oldName, newName, false),
		Undoable: true,
	}, nil)
}

// DeleteBookmark deletes name via `jj bookmark delete -- <name>`.
func (m *Model) DeleteBookmark(name string) {
	if m.svc == nil || name == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Delete bookmark " + name,
		Args:     jj.BookmarkDeleteArgs(name),
		Undoable: true,
	}, nil)
}

// ForgetBookmark forgets name via `jj bookmark forget -- <name>`.
func (m *Model) ForgetBookmark(name string) {
	if m.svc == nil || name == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Forget bookmark " + name,
		Args:     jj.BookmarkForgetArgs(false, name),
		Undoable: true,
	}, nil)
}

// TrackBookmark tracks remote bookmark symbol (`name@remote`) via `jj bookmark track -- <symbol>`.
func (m *Model) TrackBookmark(symbol string) {
	if m.svc == nil || symbol == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Track " + symbol,
		Args:     jj.BookmarkTrackArgs(symbol),
		Undoable: true,
	}, nil)
}

// UntrackBookmark untracks remote bookmark symbol (`name@remote`) via `jj bookmark untrack -- <symbol>`.
func (m *Model) UntrackBookmark(symbol string) {
	if m.svc == nil || symbol == "" {
		return
	}
	m.RunWriteOp(repo.WriteOp{
		Label:    "Untrack " + symbol,
		Args:     jj.BookmarkUntrackArgs(symbol),
		Undoable: true,
	}, nil)
}

// Undo executes `jj undo` on the repository write queue and shows a Redo toast.
func (m *Model) Undo() {
	if m.svc == nil {
		return
	}
	if m.isReadOnlyState() {
		if m.Toasts != nil {
			m.Toasts.Push("Undo disabled in read-only --at-op mode", toast.SeverityWarn, "", nil)
		}
		return
	}
	op := repo.WriteOp{
		Label: "Undo",
		Args:  jj.UndoArgs(),
	}
	ch := m.svc.Submit(context.Background(), op)
	go func() {
		res := <-ch
		m.dispatch(func() {
			if res.Err != nil {
				if m.Toasts != nil {
					m.Toasts.Push(res.Err.Error(), toast.SeverityError, "", nil)
				}
				return
			}
			if m.Toasts != nil {
				m.Toasts.Push("Undid last operation", toast.SeverityInfo, "Redo", func() {
					m.Redo()
				})
			}
			m.pendingWCSelect = true
			m.selectedChangeID = ""
			m.Refresh()
			if m.OpLogOpen != nil && m.OpLogOpen.Peek() {
				m.RefreshOpLog()
			}
		})
	}()
}

// Redo executes `jj redo` on the repository write queue and shows an Undo toast.
func (m *Model) Redo() {
	if m.svc == nil {
		return
	}
	if m.isReadOnlyState() {
		if m.Toasts != nil {
			m.Toasts.Push("Redo disabled in read-only --at-op mode", toast.SeverityWarn, "", nil)
		}
		return
	}
	op := repo.WriteOp{
		Label: "Redo",
		Args:  jj.RedoArgs(),
	}
	ch := m.svc.Submit(context.Background(), op)
	go func() {
		res := <-ch
		m.dispatch(func() {
			if res.Err != nil {
				if m.Toasts != nil {
					m.Toasts.Push(res.Err.Error(), toast.SeverityError, "", nil)
				}
				return
			}
			if m.Toasts != nil {
				m.Toasts.Push("Redid operation", toast.SeverityInfo, "Undo", func() {
					m.Undo()
				})
			}
			m.pendingWCSelect = true
			m.selectedChangeID = ""
			m.Refresh()
			if m.OpLogOpen != nil && m.OpLogOpen.Peek() {
				m.RefreshOpLog()
			}
		})
	}()
}

// Close releases background repository services, toast timers, and watchers.
func (m *Model) Close() {
	if m.cancelOpList != nil {
		m.cancelOpList()
	}
	if m.cancelOpDetail != nil {
		m.cancelOpDetail()
	}
	if m.cancelEvolog != nil {
		m.cancelEvolog()
	}
	if m.cancelAnnotate != nil {
		m.cancelAnnotate()
	}
	if m.cancel != nil {
		m.cancel()
	}
	if m.HunkPicker != nil {
		m.HunkPicker.Close()
	}
	if m.MsgEditor != nil {
		m.MsgEditor.Close()
	}
	if m.MergeEditor != nil {
		m.MergeEditor.Close()
	}
	if m.RemotesState != nil {
		m.RemotesState.Close()
	}
	if m.AskpassState != nil {
		m.AskpassState.Close()
	}
	if m.Toasts != nil {
		m.Toasts.Close()
	}
	if m.svc != nil {
		m.svc.Close()
	}
}

func (m *Model) startLogStream() {
	if m.svc == nil {
		return
	}
	revset := m.ActiveRevset.Peek()
	limit := m.LogLimit.Peek()
	m.LoadingLog.Set(true)

	m.svc.StreamLog(revset, limit, func(_ uint64, rows []jj.LogRow, lay graph.Layout, final bool, err error) {
		m.dispatch(func() {
			if err != nil {
				// Preserve prior valid rows on revset or command errors!
				m.RevsetError.Set(err.Error())
				if final {
					m.LoadingLog.Set(false)
				}
				return
			}
			m.RevsetError.Set("")
			m.RawRows.Set(rows)
			m.GraphLay = lay
			m.HasMore = len(rows) >= limit
			m.Rows.Set(logview.BuildItems(rows, lay, m.ShowGitRemote.Peek(), m.ShowRawGraph.Peek()))
			if final {
				m.LoadingLog.Set(false)
			}

			curSel := m.SelectedCommitID.Peek()
			selExists := false
			var wcID string
			var changeMatchID string
			changeMatchCount := 0
			for _, row := range rows {
				if row.CommitID == curSel && curSel != "" {
					selExists = true
				}
				if row.WC && wcID == "" {
					wcID = row.CommitID
				}
				if !m.pendingWCSelect && m.selectedChangeID != "" && row.ChangeID == m.selectedChangeID {
					changeMatchID = row.CommitID
					changeMatchCount++
				}
			}
			// Never clobber an existing non-empty selection on partial streaming batches;
			// wait until the final batch confirms the commit is absent from the revset.
			if !selExists && len(rows) > 0 && (final || curSel == "") {
				switch {
				case changeMatchCount == 1:
					m.SelectedCommitID.Set(changeMatchID)
				case wcID != "":
					m.SelectedCommitID.Set(wcID)
				default:
					m.SelectedCommitID.Set(rows[0].CommitID)
				}
			} else if final && len(rows) == 0 {
				m.selectedChangeID = ""
				m.SelectedCommitID.Set("")
				m.Revision.Set(nil)
				if m.DescribeState != nil {
					m.DescribeState.BindRevision(nil, m.svc != nil && m.svc.ReadOnlyAtOp())
				}
				m.RevisionVersion.Update(func(v int) int { return v + 1 })
			}
			if final {
				m.pendingWCSelect = false
				m.staleCommitID = ""
			}
		})
	})
}

func (m *Model) loadRevision(commitID string) {
	if m.svc == nil || commitID == "" {
		return
	}
	m.LoadingRev.Set(true)
	m.RevError.Set("")
	m.svc.LoadRevision(commitID, func(_ uint64, bundle repo.RevisionBundle, err error) {
		m.dispatch(func() {
			if curSel := m.SelectedCommitID.Peek(); curSel != "" && curSel != commitID {
				return
			}
			m.LoadingRev.Set(false)
			if err != nil {
				m.RevError.Set(err.Error())
				return
			}
			if bundle.Details.Hidden && commitID == m.staleCommitID {
				return
			}
			m.RevError.Set("")
			b := bundle
			m.selectedChangeID = b.Details.ChangeID
			m.Revision.Set(&b)
			if m.DescribeState != nil {
				m.DescribeState.BindRevision(&b, m.svc != nil && m.svc.ReadOnlyAtOp())
			}
			m.ForceLoadPath.Set("")
			if len(b.Files) > 0 {
				curFile := m.SelectedFile.Peek()
				keep := false
				for _, f := range b.Files {
					if f.DisplayPath() == curFile {
						keep = true
						break
					}
				}
				if !keep {
					m.SelectedFile.Set(b.Files[0].DisplayPath())
				}
			} else {
				m.SelectedFile.Set("")
			}
			m.RevisionVersion.Update(func(v int) int { return v + 1 })
			if m.AnnotateState != nil {
				m.AnnotateState.Files.Set(b.Files)
			}
			if m.RightTab != nil {
				switch m.RightTab.Peek() {
				case 1:
					m.refreshEvolog(b.Details.CommitID)
				case 2:
					m.refreshAnnotate()
				}
			}
		})
	})
}

func (m *Model) refreshEvolog(commitID string) {
	if m.svc == nil || m.EvologState == nil {
		return
	}
	commitID = strings.TrimSpace(commitID)
	if commitID == "" {
		m.EvologState.SetResult("", nil, nil)
		return
	}
	if m.cancelEvolog != nil {
		m.cancelEvolog()
	}
	m.evologSeq++
	seq := m.evologSeq
	m.EvologState.CommitID.Set(commitID)
	m.EvologState.Loading.Set(true)
	m.EvologState.ErrMsg.Set("")
	m.cancelEvolog = m.svc.LoadEvolog(commitID, 200, func(entries []jj.EvologEntry, err error) {
		m.dispatch(func() {
			if m.evologSeq != seq || m.EvologState == nil {
				return
			}
			if cur := m.SelectedCommitID.Peek(); cur != "" && cur != commitID {
				return
			}
			m.EvologState.SetResult(commitID, entries, err)
		})
	})
}

func (m *Model) refreshAnnotate() {
	if m.svc == nil || m.AnnotateState == nil {
		return
	}
	if m.cancelAnnotate != nil {
		m.cancelAnnotate()
		m.cancelAnnotate = nil
	}
	m.annotateSeq++
	seq := m.annotateSeq

	b := m.Revision.Peek()
	if b == nil {
		m.AnnotateState.SetResult("", "", nil, nil)
		return
	}
	cid := strings.TrimSpace(b.Details.CommitID)
	if cid == "" {
		cid = strings.TrimSpace(m.SelectedCommitID.Peek())
	}
	path := strings.TrimSpace(m.SelectedFile.Peek())
	if path == "" && len(b.Files) > 0 {
		path = b.Files[0].DisplayPath()
	}
	m.AnnotateState.Files.Set(b.Files)
	if cid == "" || path == "" {
		m.AnnotateState.SetResult(cid, "", nil, nil)
		return
	}

	for _, f := range b.Files {
		if f.DisplayPath() == path {
			if f.Meta.FileType == "symlink" || f.Kind == repo.DiffKindSymlink {
				m.AnnotateState.SetDisabled(cid, path, "Annotate is disabled for symbolic links.")
				return
			}
			if f.Kind == repo.DiffKindBinary {
				m.AnnotateState.SetDisabled(cid, path, "Annotate is disabled for binary files.")
				return
			}
			if f.Meta.Status == "removed" {
				m.AnnotateState.SetDisabled(cid, path, "Annotate is disabled for removed files.")
				return
			}
			break
		}
	}

	m.AnnotateState.DisabledReason.Set("")
	m.AnnotateState.CommitID.Set(cid)
	m.AnnotateState.FilePath.Set(path)
	m.AnnotateState.Loading.Set(true)
	m.AnnotateState.ErrMsg.Set("")
	m.cancelAnnotate = m.svc.LoadAnnotate(cid, path, func(lines []jj.AnnotationLine, err error) {
		m.dispatch(func() {
			if m.annotateSeq != seq || m.AnnotateState == nil {
				return
			}
			if cur := m.SelectedCommitID.Peek(); cur != "" && cur != cid {
				return
			}
			if curPath := m.SelectedFile.Peek(); curPath != "" && curPath != path {
				return
			}
			m.AnnotateState.SetResult(cid, path, lines, err)
		})
	})
}

func (m *Model) rebuildLogItems() {
	if m.LogState != nil {
		logview.ClearHover(m.LogState)
	}
	rows := m.RawRows.Peek()
	m.Rows.Set(logview.BuildItems(rows, m.GraphLay, m.ShowGitRemote.Peek(), m.ShowRawGraph.Peek()))
}

func (m *Model) paletteItems() []command.Item {
	loc := i18n.Current()
	t := func(k string) string { return i18n.FormatIn(loc, k, nil) }
	if m.KeymapVersion != nil {
		_ = m.KeymapVersion.Get()
	}
	km := m.Keymap
	if km == nil {
		km = keymap.DefaultMap()
	}

	b := m.Revision.Get()
	hasSel := b != nil
	isWC := b != nil && b.Details.WC
	ro := m.isReadOnlyAtOp()

	layoutLabel := t("palette_switchDiffSplit")
	if m.DiffLayout.Get() == editor.DiffSplit {
		layoutLabel = t("palette_switchDiffUnified")
	}
	cmdLogLabel := t("palette_showCmdLog")
	if m.CmdLogOpen.Get() {
		cmdLogLabel = t("palette_hideCmdLog")
	}
	opLogLabel := t("palette_showOpLog")
	if m.OpLogOpen != nil && m.OpLogOpen.Get() {
		opLogLabel = t("palette_hideOpLog")
	}
	rawLabel := t("palette_showRawGraph")
	if m.ShowRawGraph.Get() {
		rawLabel = t("palette_hideRawGraph")
	}
	gitLabel := t("palette_showGitRemote")
	if m.ShowGitRemote.Get() {
		gitLabel = t("palette_hideGitRemote")
	}

	canEdit := !ro && m.DescribeState != nil && m.DescribeState.CanEdit.Get()
	canCommit := !ro && m.DescribeState != nil && m.DescribeState.CanCommit.Get()

	var splitSC ui.KeyShortcut
	if sk := km.Single(keymap.ActionLogSplit); !sk.IsZero() {
		var mods ui.Modifiers
		if sk.Shift {
			mods = ui.Shift
		}
		splitSC = ui.KeyShortcut{Mods: mods, Key: sk.Key}
	}

	items := []command.Item{
		{ID: "refresh", Title: t("palette_refresh"), Keywords: "reload sync", Shortcut: km.Global(keymap.ActionGlobalRefresh)},
		{ID: "describe-save", Title: t("palette_describeSave"), Keywords: "describe save commit message", Shortcut: km.Global(keymap.ActionGlobalDescribeSave), Disabled: !canEdit},
		{ID: "commit-wc", Title: t("palette_commitWC"), Keywords: "commit working copy save", Shortcut: km.Global(keymap.ActionGlobalCommit), Disabled: !canCommit},
		{ID: "undo", Title: t("palette_undo"), Keywords: "undo revert op", Shortcut: km.Global(keymap.ActionGlobalUndo), Disabled: ro},
		{ID: "redo", Title: t("palette_redo"), Keywords: "redo op", Shortcut: km.Global(keymap.ActionGlobalRedo), Disabled: ro},
		{ID: "focus-revset", Title: t("palette_focusRevset"), Keywords: "search filter revset", Shortcut: km.Global(keymap.ActionGlobalFocusRevset)},
		{ID: "jump-wc", Title: t("palette_jumpWC"), Keywords: "working copy current @"},
		{ID: "toggle-diff", Title: layoutLabel, Keywords: "unified split diff", Shortcut: km.Global(keymap.ActionGlobalDiffMode)},
		{ID: "toggle-cmdlog", Title: cmdLogLabel, Keywords: "command log cli", Shortcut: km.Global(keymap.ActionGlobalCmdLog)},
		{ID: "toggle-oplog", Title: opLogLabel, Keywords: "operation log history time travel at-op restore revert", Shortcut: km.Global(keymap.ActionGlobalOpLog)},
		{ID: "exit-at-op", Title: t("palette_exitAtOp"), Keywords: "at-op exit read-only present", Disabled: !ro},
		{ID: "toggle-raw-graph", Title: rawLabel, Keywords: "graph unicode debug"},
		{ID: "toggle-git-remote", Title: gitLabel, Keywords: "colocated git bookmark remote"},
		{ID: "copy-change", Title: t("palette_copyChange"), Keywords: "clipboard change id", Disabled: !hasSel},
		{ID: "copy-commit", Title: t("palette_copyCommit"), Keywords: "clipboard commit sha id", Disabled: !hasSel},
		{ID: "compare-wc", Title: t("palette_compareWC"), Keywords: "diff interdiff compare", Disabled: !hasSel || isWC},
		{ID: "rebase", Title: t("palette_rebase"), Keywords: "rebase move onto after before", Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable},
		{ID: "split", Title: t("palette_split"), Keywords: "interactive hunk commit split", Shortcut: splitSC, Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable},
		{ID: "squash-interactive", Title: t("palette_squashInteractive"), Keywords: "squash interactive tool", Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable || len(b.Details.Parents) == 0},
		{ID: "restore-interactive", Title: t("palette_restoreInteractive"), Keywords: "restore revert interactive tool", Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable || len(b.Details.Parents) == 0},
		{ID: "diffedit", Title: t("palette_diffedit"), Keywords: "diffedit touch up hunk", Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable},
		{ID: "resolve", Title: t("palette_resolve"), Keywords: "conflict merge resolve", Disabled: ro || !hasSel || b.Details.IsRoot() || b.Details.Immutable || !b.Details.Conflict},
		{ID: "resolve-divergence", Title: t("palette_resolveDivergence"), Keywords: "divergent change resolve", Disabled: ro || !hasSel || !b.Details.Divergent},
		{ID: "git-fetch", Title: t("palette_gitFetch"), Keywords: "fetch remote pull sync", Shortcut: km.Global(keymap.ActionGlobalFetch), Disabled: ro},
		{ID: "git-push", Title: t("palette_gitPush"), Keywords: "push remote publish bookmark", Shortcut: km.Global(keymap.ActionGlobalPush), Disabled: ro},
		{ID: "update-stale", Title: t("palette_updateStale"), Keywords: "workspace stale recover", Disabled: ro || m.StaleWarning.Get() == ""},
		{ID: "open-repo", Title: t("palette_openRepo"), Keywords: "workspace switch window", Shortcut: km.Global(keymap.ActionGlobalOpenRepo), Disabled: m.OnOpenRepoDialog == nil},
		{ID: "settings", Title: t("palette_settings"), Keywords: "settings preferences keymap theme", Shortcut: km.Global(keymap.ActionGlobalSettings), Disabled: m.OnOpenSettings == nil},
	}

	if m.Updater != nil && m.Updater.Enabled() {
		items = append(items, command.Item{
			ID:       "check-updates",
			Title:    t("updater_paletteCheck"),
			Keywords: "update upgrade release check version",
		})
	}

	presets := logview.Presets
	if m.RevsetPresets != nil {
		presets = m.RevsetPresets.Get()
	}
	for _, preset := range presets {
		items = append(items, command.Item{
			ID:       "preset:" + preset,
			Title:    i18n.FormatIn(loc, "workspace_revsetPreset", map[string]any{"preset": preset}),
			Keywords: "revset filter " + preset,
		})
	}
	return items
}

func (m *Model) runCommand(id string) {
	if preset, ok := strings.CutPrefix(id, "preset:"); ok {
		m.RevsetDraft.Set(preset)
		m.ApplyRevset(preset)
		return
	}
	switch id {
	case "refresh":
		m.Refresh()
	case "describe-save":
		if !m.isReadOnlyState() && m.DescribeState != nil {
			m.DescribeState.SaveDescribe()
		}
	case "commit-wc":
		if !m.isReadOnlyState() && m.DescribeState != nil {
			m.DescribeState.Commit()
		}
	case "undo":
		m.Undo()
	case "redo":
		m.Redo()
	case "focus-revset":
		if m.LogState.RevsetInputEl.Valid() {
			m.LogState.RevsetInputEl.Focus()
		}
	case "jump-wc":
		for _, it := range m.Rows.Peek() {
			if it.Row.WC {
				m.SelectedCommitID.Set(it.Key())
				return
			}
		}
	case "toggle-diff":
		m.ToggleDiffLayout()
	case "toggle-cmdlog":
		m.ToggleCmdLog()
	case "toggle-oplog":
		m.ToggleOpLog()
	case "exit-at-op":
		m.ExitAtOp()
	case "toggle-raw-graph":
		m.ToggleRawGraph()
	case "toggle-git-remote":
		m.ToggleGitRemote()
	case "copy-change":
		if b := m.Revision.Peek(); b != nil {
			m.copyText(b.Details.ChangeID)
		}
	case "copy-commit":
		if b := m.Revision.Peek(); b != nil {
			m.copyText(b.Details.CommitID)
		}
	case "compare-wc":
		if b := m.Revision.Peek(); b != nil {
			m.CompareWithWorkingCopy(b.Details.CommitID)
		}
	case "rebase":
		var ids []string
		if m.SelectedSet.PeekLen() > 1 {
			for _, it := range m.RawRows.Peek() {
				if m.SelectedSet.PeekHas(it.CommitID) && !it.IsRoot() && !it.Immutable {
					ids = append(ids, it.CommitID)
				}
			}
		}
		if len(ids) == 0 {
			if sel := m.SelectedCommitID.Peek(); sel != "" {
				ids = []string{sel}
			}
		}
		if len(ids) > 0 {
			m.OpenRebase(ids)
		}
	case "split":
		if row, ok := m.selectedLogRow(); ok {
			m.SplitRevision(row, "")
		}
	case "squash-interactive":
		if row, ok := m.selectedLogRow(); ok {
			m.SquashInteractive(row)
		}
	case "restore-interactive":
		if row, ok := m.selectedLogRow(); ok {
			m.RestoreInteractive(row)
		}
	case "diffedit":
		if row, ok := m.selectedLogRow(); ok {
			m.DiffEditRevision(row)
		}
	case "resolve":
		if row, ok := m.selectedLogRow(); ok {
			m.ResolveConflictsForRow(row)
		}
	case "resolve-divergence":
		if row, ok := m.selectedLogRow(); ok && row.Divergent {
			m.OpenDivergence(row.ChangeID, row.CommitID)
		}
	case "settings":
		if m.OnOpenSettings != nil {
			m.OnOpenSettings()
		}
	case "check-updates":
		m.CheckForUpdates(true)
	case "git-fetch":
		m.OpenFetch()
	case "git-push":
		m.OpenPush()
	case "update-stale":
		m.UpdateStaleWorkingCopy()
	case "open-repo":
		if m.OnOpenRepoDialog != nil {
			m.OnOpenRepoDialog()
		}
	}
}

func (m *Model) copyText(text string) {
	if m.OnCopyOverride != nil {
		m.OnCopyOverride(text)
	}
	if m.lastStatusCtx != nil {
		m.lastStatusCtx.WriteClipboard(text)
		m.lastStatusCtx.Toast(i18n.TPeek("workspace_toastCopied"))
	}
}

// GetPost returns the configured UI-thread dispatcher safely.
func (m *Model) GetPost() func(func()) {
	m.postMu.RLock()
	p := m.Post
	m.postMu.RUnlock()
	return p
}

func (m *Model) dispatch(fn func()) {
	if fn == nil {
		return
	}
	if p := m.GetPost(); p != nil {
		p(fn)
		return
	}
	fn()
}

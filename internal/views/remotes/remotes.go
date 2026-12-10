// Package remotes implements the Git Fetch / Push modal dialog, including
// remote and bookmark scope selection, streaming stderr progress with
// cancellation, --dry-run push preview, behind-bookmark warnings, and smart
// push refusal actions.
package remotes

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/i18n"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/theme"
)

// Mode constants select between Git Fetch and Git Push inside the dialog.
const (
	ModeFetch = 0
	ModePush  = 1
)

// Push scope constants align with the segmented control indices in Push mode.
const (
	ScopeDefault  = 0
	ScopeBookmark = 1
	ScopeTracked  = 2
	ScopeAll      = 3
)

// Phase represents the lifecycle state of a remote operation flow.
type Phase int

const (
	PhaseConfigure Phase = iota
	PhasePreview
	PhaseRunning
	PhaseDone
)

// RefusalKind classifies actionable Git push errors reported by jj.
type RefusalKind int

const (
	RefusalNone RefusalKind = iota
	RefusalEmptyDesc
	RefusalPrivate
	RefusalConflicts
	RefusalBehindOrRejected
)

// PushRefusal describes a structured push failure and any rejected commit ID.
type PushRefusal struct {
	Kind     RefusalKind
	CommitID string
	Message  string
}

const maxLogLines = 200

var (
	progressPctRe    = regexp.MustCompile(`(?:^|[\s:(])(\d{1,3})%`)
	wontPushCommitRe = regexp.MustCompile(`(?i)won't push commit ([0-9a-f]{7,40})`)
	rejectedCommitRe = regexp.MustCompile(`(?i)rejected commit:\s+\S+\s+([0-9a-f]{7,40})`)
)

// State holds reactive state and callbacks for the Git Fetch/Push dialog.
type State struct {
	Open  *ui.Signal[bool]
	Mode  *ui.Signal[int]
	Phase *ui.Signal[Phase]

	Remotes        *ui.Signal[[]jj.GitRemote]
	SelectedRemote *ui.Signal[string]
	AllRemotes     *ui.Signal[bool]
	LoadingRemotes *ui.Signal[bool]

	Bookmarks        *ui.Signal[[]jj.BookmarkRef]
	SelectedBookmark *ui.Signal[string]
	PushScopeIdx     *ui.Signal[int]

	FetchTracked      *ui.Signal[bool]
	FetchBranchFilter *ui.Signal[string]

	PushDeleted    *ui.Signal[bool]
	AllowEmptyDesc *ui.Signal[bool]
	AllowPrivate   *ui.Signal[bool]
	AllowConflicts *ui.Signal[bool]

	PreviewText    *ui.Signal[string]
	PreviewLoading *ui.Signal[bool]
	BehindWarning  *ui.Signal[string]

	Running  *ui.Signal[bool]
	Progress *ui.Signal[float64]
	LogLines *ui.Signal[[]string]
	ErrMsg   *ui.Signal[string]
	Refusal  *ui.Signal[PushRefusal]

	OnRunFetch       func(args []string, onLine func(string), onDone func(repo.WriteResult)) (cancel func())
	OnRunPushDryRun  func(opts jj.GitPushOpts, onDone func(repo.WriteResult)) (cancel func())
	OnRunPush        func(opts jj.GitPushOpts, onLine func(string), onDone func(repo.WriteResult)) (cancel func())
	OnDescribeCommit func(commitID string)
	OnSelectCommit   func(commitID string)
	OnMoveBookmark   func(name, targetRev string)
	OnRefreshRemotes func()

	mu           sync.Mutex
	activeCancel func()
	runSeq       uint64
	closed       bool
}

// NewState initializes reactive signals for the Fetch/Push modal dialog.
func NewState() *State {
	return &State{
		Open:              ui.NewSignal(false),
		Mode:              ui.NewSignal(ModeFetch),
		Phase:             ui.NewSignal(PhaseConfigure),
		Remotes:           ui.NewSignalFunc([]jj.GitRemote(nil), nil),
		SelectedRemote:    ui.NewSignal(""),
		AllRemotes:        ui.NewSignal(false),
		LoadingRemotes:    ui.NewSignal(false),
		Bookmarks:         ui.NewSignalFunc([]jj.BookmarkRef(nil), nil),
		SelectedBookmark:  ui.NewSignal(""),
		PushScopeIdx:      ui.NewSignal(ScopeDefault),
		FetchTracked:      ui.NewSignal(false),
		FetchBranchFilter: ui.NewSignal(""),
		PushDeleted:       ui.NewSignal(false),
		AllowEmptyDesc:    ui.NewSignal(false),
		AllowPrivate:      ui.NewSignal(false),
		AllowConflicts:    ui.NewSignal(false),
		PreviewText:       ui.NewSignal(""),
		PreviewLoading:    ui.NewSignal(false),
		BehindWarning:     ui.NewSignal(""),
		Running:           ui.NewSignal(false),
		Progress:          ui.NewSignal(0.0),
		LogLines:          ui.NewSignalFunc([]string(nil), nil),
		ErrMsg:            ui.NewSignal(""),
		Refusal:           ui.NewSignal(PushRefusal{}),
	}
}

// OpenForFetch resets transient run state and opens the modal in Fetch mode.
func (st *State) OpenForFetch(remotes []jj.GitRemote, bms []jj.BookmarkRef) {
	if st == nil {
		return
	}
	st.openWithMode(ModeFetch, remotes, bms)
}

// OpenForPush resets transient run state and opens the modal in Push mode.
func (st *State) OpenForPush(remotes []jj.GitRemote, bms []jj.BookmarkRef) {
	if st == nil {
		return
	}
	st.openWithMode(ModePush, remotes, bms)
}

func (st *State) openWithMode(mode int, remotes []jj.GitRemote, bms []jj.BookmarkRef) {
	st.CancelActive()
	st.Mode.Set(mode)
	st.Phase.Set(PhaseConfigure)
	st.AllRemotes.Set(false)
	st.FetchTracked.Set(false)
	st.FetchBranchFilter.Set("")
	st.PushDeleted.Set(false)
	st.AllowEmptyDesc.Set(false)
	st.AllowPrivate.Set(false)
	st.AllowConflicts.Set(false)
	st.PreviewText.Set("")
	st.PreviewLoading.Set(false)
	st.Running.Set(false)
	st.Progress.Set(0)
	st.LogLines.Set(nil)
	st.ErrMsg.Set("")
	st.Refusal.Set(PushRefusal{})
	st.SetRemotes(remotes)
	st.SetBookmarks(bms)
	if len(st.localBookmarkNames()) > 0 {
		st.PushScopeIdx.Set(ScopeBookmark)
	} else {
		st.PushScopeIdx.Set(ScopeDefault)
	}
	st.updateBehindWarning()
	st.Open.Set(true)
}

// SetRemotes updates the configured Git remote list and ensures a valid default selection.
func (st *State) SetRemotes(remotes []jj.GitRemote) {
	if st == nil {
		return
	}
	st.LoadingRemotes.Set(false)
	cp := append([]jj.GitRemote(nil), remotes...)
	st.Remotes.Set(cp)

	cur := st.SelectedRemote.Peek()
	hasCur := false
	hasOrigin := false
	for _, r := range cp {
		if r.Name == cur && cur != "" {
			hasCur = true
		}
		if r.Name == "origin" {
			hasOrigin = true
		}
	}
	if !hasCur {
		switch {
		case hasOrigin:
			st.SelectedRemote.Set("origin")
		case len(cp) > 0:
			st.SelectedRemote.Set(cp[0].Name)
		default:
			st.SelectedRemote.Set("")
		}
	}
	st.updateBehindWarning()
}

// SetBookmarks updates known bookmarks and preserves or defaults SelectedBookmark.
func (st *State) SetBookmarks(bms []jj.BookmarkRef) {
	if st == nil {
		return
	}
	cp := append([]jj.BookmarkRef(nil), bms...)
	st.Bookmarks.Set(cp)

	locals := st.localBookmarkNames()
	cur := st.SelectedBookmark.Peek()
	valid := false
	for _, name := range locals {
		if name == cur {
			valid = true
			break
		}
	}
	if !valid {
		if len(locals) > 0 {
			st.SelectedBookmark.Set(locals[0])
		} else {
			st.SelectedBookmark.Set("")
		}
	}
	st.updateBehindWarning()
}

func (st *State) updateBehindWarning() {
	if st == nil {
		return
	}
	behind := DetectBehindBookmarks(st.SelectedRemote.Peek(), st.Bookmarks.Peek())
	if len(behind) == 0 {
		st.BehindWarning.Set("")
		return
	}
	names := make([]string, 0, len(behind))
	for _, b := range behind {
		if b.Conflict {
			names = append(names, b.Name+" (conflicted)")
		} else if b.AheadCount != nil {
			names = append(names, fmt.Sprintf("%s (behind %s by %d)", b.Name, b.Remote, *b.AheadCount))
		} else {
			names = append(names, b.Name)
		}
	}
	st.BehindWarning.Set(i18n.TfPeek("remotes_behindWarn", map[string]any{"names": strings.Join(names, ", ")}))
}

func (st *State) remoteOptions() []string {
	list := st.Remotes.Get()
	out := make([]string, 0, len(list))
	for _, r := range list {
		out = append(out, r.Name)
	}
	return out
}

func (st *State) localBookmarkNames() []string {
	bms := st.Bookmarks.Peek()
	var out []string
	seen := make(map[string]struct{})
	for _, b := range bms {
		if b.Remote != "" || !b.Present {
			continue
		}
		if _, dup := seen[b.Name]; dup {
			continue
		}
		seen[b.Name] = struct{}{}
		out = append(out, b.Name)
	}
	return out
}

func (st *State) bookmarkOptions() []string {
	bms := st.Bookmarks.Get()
	var out []string
	seen := make(map[string]struct{})
	for _, b := range bms {
		if b.Remote != "" || !b.Present {
			continue
		}
		if _, dup := seen[b.Name]; dup {
			continue
		}
		seen[b.Name] = struct{}{}
		out = append(out, b.Name)
	}
	return out
}

// BuildFetchArgs constructs the `jj git fetch` CLI arguments for the current form values.
func (st *State) BuildFetchArgs() []string {
	if st == nil {
		return jj.GitFetchArgs("", false, false, nil, nil)
	}
	var branches []string
	for _, field := range strings.Fields(st.FetchBranchFilter.Peek()) {
		branches = append(branches, field)
	}
	return jj.GitFetchArgs(
		st.SelectedRemote.Peek(),
		st.AllRemotes.Peek(),
		st.FetchTracked.Peek(),
		branches,
		nil,
	)
}

// BuildPushOpts constructs `jj.GitPushOpts` for the current form values (without --allow-new).
func (st *State) BuildPushOpts(dryRun bool) jj.GitPushOpts {
	if st == nil {
		return jj.GitPushOpts{DryRun: dryRun}
	}
	opts := jj.GitPushOpts{
		Remote:                st.SelectedRemote.Peek(),
		Deleted:               st.PushDeleted.Peek(),
		AllowEmptyDescription: st.AllowEmptyDesc.Peek(),
		AllowPrivate:          st.AllowPrivate.Peek(),
		AllowConflicts:        st.AllowConflicts.Peek(),
		DryRun:                dryRun,
	}
	switch st.PushScopeIdx.Peek() {
	case ScopeBookmark:
		if bm := strings.TrimSpace(st.SelectedBookmark.Peek()); bm != "" {
			opts.Bookmarks = []string{bm}
		}
	case ScopeTracked:
		opts.Tracked = true
	case ScopeAll:
		opts.All = true
	}
	return opts
}

// TriggerFetch starts an asynchronous streaming `jj git fetch`.
func (st *State) TriggerFetch() {
	if st == nil || st.OnRunFetch == nil {
		return
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	if prev := st.activeCancel; prev != nil {
		prev()
		st.activeCancel = nil
	}
	st.runSeq++
	seq := st.runSeq
	st.mu.Unlock()

	st.ErrMsg.Set("")
	st.Refusal.Set(PushRefusal{})
	st.PreviewText.Set("")
	st.PreviewLoading.Set(false)
	st.LogLines.Set(nil)
	st.Running.Set(true)
	st.Phase.Set(PhaseRunning)
	st.Progress.Set(-1)

	args := st.BuildFetchArgs()
	cancel := st.OnRunFetch(args, func(line string) {
		st.onStreamLine(seq, line)
	}, func(res repo.WriteResult) {
		st.onStreamDone(seq, i18n.TPeek("remotes_fetchDone"), res)
	})

	st.mu.Lock()
	if st.runSeq == seq && !st.closed && st.Running.Peek() {
		st.activeCancel = cancel
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()
	if cancel != nil && (st.closed || st.runSeq != seq) {
		cancel()
	}
}

// TriggerPreviewPush executes `jj git push --dry-run` to preview changes before pushing.
func (st *State) TriggerPreviewPush() {
	if st == nil || st.OnRunPushDryRun == nil {
		return
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	if prev := st.activeCancel; prev != nil {
		prev()
		st.activeCancel = nil
	}
	st.runSeq++
	seq := st.runSeq
	st.mu.Unlock()

	st.ErrMsg.Set("")
	st.Refusal.Set(PushRefusal{})
	st.PreviewText.Set("")
	st.PreviewLoading.Set(true)
	st.Phase.Set(PhaseConfigure)
	st.updateBehindWarning()

	opts := st.BuildPushOpts(true)
	cancel := st.OnRunPushDryRun(opts, func(res repo.WriteResult) {
		st.mu.Lock()
		if st.runSeq != seq || st.closed {
			st.mu.Unlock()
			return
		}
		st.activeCancel = nil
		st.mu.Unlock()

		st.PreviewLoading.Set(false)
		combined := combineOutput(string(res.Res.Stdout), string(res.Res.Stderr))

		if res.Err != nil {
			if errors.Is(res.Err, context.Canceled) {
				st.ErrMsg.Set(i18n.TPeek("remotes_cancelled"))
				return
			}
			ref := ClassifyPushRefusal(res.Err, combined)
			st.Refusal.Set(ref)
			st.ErrMsg.Set(res.Err.Error())
			if combined != "" {
				st.PreviewText.Set(combined)
			}
			st.Phase.Set(PhaseDone)
			return
		}

		if combined == "" {
			combined = i18n.TPeek("remotes_dryRunUnchanged")
		}
		st.PreviewText.Set(combined)
		if warn := DetectDryRunBehindWarning(combined); warn != "" {
			st.BehindWarning.Set(warn)
		}
		st.Phase.Set(PhasePreview)
	})

	st.mu.Lock()
	if st.runSeq == seq && !st.closed && st.PreviewLoading.Peek() {
		st.activeCancel = cancel
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()
	if cancel != nil && (st.closed || st.runSeq != seq) {
		cancel()
	}
}

// TriggerConfirmPush executes an asynchronous streaming `jj git push`.
func (st *State) TriggerConfirmPush() {
	if st == nil || st.OnRunPush == nil {
		return
	}
	st.mu.Lock()
	if st.closed {
		st.mu.Unlock()
		return
	}
	if prev := st.activeCancel; prev != nil {
		prev()
		st.activeCancel = nil
	}
	st.runSeq++
	seq := st.runSeq
	st.mu.Unlock()

	st.ErrMsg.Set("")
	st.Refusal.Set(PushRefusal{})
	st.PreviewLoading.Set(false)
	st.LogLines.Set(nil)
	st.Running.Set(true)
	st.Phase.Set(PhaseRunning)
	st.Progress.Set(-1)

	opts := st.BuildPushOpts(false)
	cancel := st.OnRunPush(opts, func(line string) {
		st.onStreamLine(seq, line)
	}, func(res repo.WriteResult) {
		st.onStreamDone(seq, i18n.TPeek("remotes_pushDone"), res)
	})

	st.mu.Lock()
	if st.runSeq == seq && !st.closed && st.Running.Peek() {
		st.activeCancel = cancel
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()
	if cancel != nil && (st.closed || st.runSeq != seq) {
		cancel()
	}
}

func (st *State) onStreamLine(seq uint64, line string) {
	st.mu.Lock()
	active := st.runSeq == seq && !st.closed
	st.mu.Unlock()
	if !active {
		return
	}
	trimmed := strings.TrimSpace(strings.Trim(line, "\r\n"))
	if trimmed != "" {
		st.appendLogLine(trimmed)
	}
	if pct, ok := ParseProgressPercent(trimmed); ok {
		st.Progress.Set(pct)
	}
}

func (st *State) onStreamDone(seq uint64, successLine string, res repo.WriteResult) {
	st.mu.Lock()
	if st.runSeq != seq || st.closed {
		st.mu.Unlock()
		return
	}
	st.activeCancel = nil
	st.mu.Unlock()

	st.Running.Set(false)
	combined := combineOutput(string(res.Res.Stdout), string(res.Res.Stderr))

	if res.Err != nil {
		st.Progress.Set(0)
		if errors.Is(res.Err, context.Canceled) {
			cancelTxt := i18n.TPeek("remotes_cancelled")
			st.ErrMsg.Set(cancelTxt)
			st.appendLogLine(cancelTxt + ".")
			st.Phase.Set(PhaseConfigure)
			return
		}
		if len(st.LogLines.Peek()) == 0 && combined != "" {
			for _, ln := range strings.Split(combined, "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					st.appendLogLine(t)
				}
			}
		}
		if st.Mode.Peek() == ModePush {
			st.Refusal.Set(ClassifyPushRefusal(res.Err, combined))
		}
		st.ErrMsg.Set(res.Err.Error())
		st.Phase.Set(PhaseDone)
		return
	}

	if len(st.LogLines.Peek()) == 0 {
		if combined != "" {
			for _, ln := range strings.Split(combined, "\n") {
				if t := strings.TrimSpace(ln); t != "" {
					st.appendLogLine(t)
				}
			}
		} else {
			st.appendLogLine(successLine)
		}
	}
	st.Progress.Set(1.0)
	st.Phase.Set(PhaseDone)
}

func (st *State) appendLogLine(line string) {
	cur := st.LogLines.Peek()
	next := make([]string, len(cur), len(cur)+1)
	copy(next, cur)
	next = append(next, line)
	if len(next) > maxLogLines {
		next = next[len(next)-maxLogLines:]
	}
	st.LogLines.Set(next)
}

// ApplyAllowEmptyDescAndPush enables --allow-empty-description and re-runs push.
func (st *State) ApplyAllowEmptyDescAndPush() {
	if st == nil {
		return
	}
	st.AllowEmptyDesc.Set(true)
	st.TriggerConfirmPush()
}

// ApplyAllowPrivateAndPush enables --allow-private and re-runs push.
func (st *State) ApplyAllowPrivateAndPush() {
	if st == nil {
		return
	}
	st.AllowPrivate.Set(true)
	st.TriggerConfirmPush()
}

// ApplyAllowConflictsAndPush enables --allow-conflicts and re-runs push.
func (st *State) ApplyAllowConflictsAndPush() {
	if st == nil {
		return
	}
	st.AllowConflicts.Set(true)
	st.TriggerConfirmPush()
}

// FetchFirst switches to Fetch mode for the currently selected remote and starts fetching.
func (st *State) FetchFirst() {
	if st == nil {
		return
	}
	st.AllRemotes.Set(false)
	st.Mode.Set(ModeFetch)
	st.TriggerFetch()
}

// CancelActive aborts any in-flight remote operation or preview immediately.
func (st *State) CancelActive() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.runSeq++
	cancel := st.activeCancel
	st.activeCancel = nil
	st.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if st.Running.Peek() {
		st.Running.Set(false)
		st.Progress.Set(0)
		st.ErrMsg.Set("Cancelled")
	}
	if st.PreviewLoading.Peek() {
		st.PreviewLoading.Set(false)
	}
}

// Close cancels any running operation and closes the dialog.
func (st *State) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.closed = true
	st.runSeq++
	cancel := st.activeCancel
	st.activeCancel = nil
	st.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	st.Running.Set(false)
	st.PreviewLoading.Set(false)
	st.Open.Set(false)
}

// ParseProgressPercent extracts a percentage progress ratio (0..1) from a
// git/jj stderr line such as `Receiving objects:  42% (10/24)`.
func ParseProgressPercent(line string) (float64, bool) {
	m := progressPctRe.FindStringSubmatch(line)
	if len(m) < 2 {
		return 0, false
	}
	val, err := strconv.Atoi(m[1])
	if err != nil || val < 0 || val > 100 {
		return 0, false
	}
	return float64(val) / 100.0, true
}

// ClassifyPushRefusal inspects push stderr and CLI errors to map refusal reasons
// into actionable UI choices and extract any rejected commit hex prefix.
func ClassifyPushRefusal(err error, stderr string) PushRefusal {
	combined := stderr
	if err != nil && !strings.Contains(combined, err.Error()) {
		if combined != "" {
			combined += "\n"
		}
		combined += err.Error()
	}
	lower := strings.ToLower(combined)
	commitID := extractCommitHex(combined)

	var cliErr *jj.CLIError
	if (errors.As(err, &cliErr) && cliErr.Kind == jj.ErrEmptyDescriptionPush) ||
		strings.Contains(lower, "since it has no description") ||
		strings.Contains(lower, "has no description") {
		return PushRefusal{Kind: RefusalEmptyDesc, CommitID: commitID, Message: combined}
	}
	if strings.Contains(lower, "since it is private") || strings.Contains(lower, "private-commits") {
		return PushRefusal{Kind: RefusalPrivate, CommitID: commitID, Message: combined}
	}
	if strings.Contains(lower, "since it has conflicts") || strings.Contains(lower, "has unresolved conflicts") {
		return PushRefusal{Kind: RefusalConflicts, CommitID: commitID, Message: combined}
	}
	if strings.Contains(lower, "stale info") ||
		strings.Contains(lower, "unexpectedly moved") ||
		strings.Contains(lower, "non-fast-forward") ||
		strings.Contains(lower, "moving bookmarks backwards") ||
		strings.Contains(lower, "is conflicted") ||
		strings.Contains(lower, "have conflicts") ||
		strings.Contains(lower, "rejected") {
		return PushRefusal{Kind: RefusalBehindOrRejected, CommitID: commitID, Message: combined}
	}
	return PushRefusal{}
}

// DetectBehindBookmarks returns tracked remote bookmarks on remote (or all
// non-git remotes when remote is empty) that are conflicted or ahead of local.
func DetectBehindBookmarks(remote string, bms []jj.BookmarkRef) []jj.BookmarkRef {
	var behind []jj.BookmarkRef
	for _, b := range bms {
		if b.Remote == "" || b.Remote == "git" || !b.Tracked {
			continue
		}
		if remote != "" && b.Remote != remote {
			continue
		}
		if b.Conflict || (!b.Synced && b.AheadCount != nil && *b.AheadCount > 0) {
			behind = append(behind, b)
		}
	}
	return behind
}

// DetectDryRunBehindWarning scans dry-run stderr for sideways/backward moves or stale state.
func DetectDryRunBehindWarning(stderr string) string {
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "backwards") || strings.Contains(lower, "sideways") {
		return i18n.TPeek("remotes_backwardsWarn")
	}
	if strings.Contains(lower, "stale info") {
		return i18n.TPeek("remotes_staleWarn")
	}
	return ""
}

func extractCommitHex(text string) string {
	if m := wontPushCommitRe.FindStringSubmatch(text); len(m) >= 2 {
		return m[1]
	}
	if m := rejectedCommitRe.FindStringSubmatch(text); len(m) >= 2 {
		return m[1]
	}
	return ""
}

func combineOutput(stdout, stderr string) string {
	stdout = strings.TrimSpace(stdout)
	stderr = strings.TrimSpace(stderr)
	switch {
	case stdout != "" && stderr != "":
		return stdout + "\n" + stderr
	case stderr != "":
		return stderr
	default:
		return stdout
	}
}

// View renders the Fetch/Push modal inside ui.Dialog.
func View(st *State) {
	if st == nil {
		return
	}

	ui.Dialog(st.Open, func(panel ui.Element) {
		panel.Style(
			s.Width(640),
			s.MaxWidth(720),
			s.Padding(16),
			s.Gap(10),
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.BorderStrong),
			s.Radius(10),
		)

		ui.DynamicOn(i18n.Locale.Get, func(string) {
			// Header + Close button.
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(func() string {
						if st.Mode.Get() == ModePush {
							return i18n.T("remotes_pushTitle")
						}
						return i18n.T("remotes_fetchTitle")
					}).Style(s.FontSize(16), s.FontWeight(s.Bold))
					ui.Text(func() string {
						r := st.SelectedRemote.Get()
						if r == "" {
							r = i18n.T("remotes_defaultRemote")
						}
						if st.Mode.Get() == ModePush {
							return i18n.Tf("remotes_descPush", map[string]any{"remote": r})
						}
						return i18n.Tf("remotes_descFetch", map[string]any{"remote": r})
					}).Style(theme.MutedSmall)
				})
				ui.Row().Style(s.Gap(6)).Children(func() {
					if st.OnRefreshRemotes != nil {
						ui.Button(i18n.TPeek("remotes_reload")).Style(s.Padding(4, 8), s.FontSize(11)).
							Disabled(func() bool { return st.Running.Get() || st.LoadingRemotes.Get() }).
							OnClick(func() {
								st.OnRefreshRemotes()
							})
					}
					ui.Button(i18n.TPeek("common_close")).Style(s.Padding(4, 10)).OnClick(func() {
						st.CancelActive()
						st.Open.Set(false)
					})
				})
			})

			// Mode switch.
			ui.Segmented(st.Mode, i18n.TPeek("remotes_modeFetch"), i18n.TPeek("remotes_modePush")).
				FillEqually().
				Label("Remote mode").
				Disabled(func() bool { return st.Running.Get() })

			ui.Column().Style(s.Width(s.Fill), s.MaxHeight(340), s.Overflow(s.Scroll), s.Gap(8)).Children(func() {
				// Remote selector row.
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
						ui.Text(i18n.TPeek("remotes_remote")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Select(st.SelectedRemote, st.remoteOptions).
							Label("Select Git remote").
							Disabled(func() bool {
								return st.Running.Get() || (st.Mode.Get() == ModeFetch && st.AllRemotes.Get())
							})
					})
					ui.Show(func() bool { return st.Mode.Get() == ModeFetch }, func() {
						ui.Column().Style(s.Padding(16, 0, 0, 0)).Children(func() {
							ui.Checkbox(st.AllRemotes, i18n.TPeek("remotes_allRemotes")).
								Disabled(func() bool { return st.Running.Get() })
						})
					})
				})

				// Mode-specific configuration controls.
				ui.Show(func() bool { return st.Mode.Get() == ModeFetch }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Checkbox(st.FetchTracked, i18n.TPeek("remotes_fetchTracked")).
							Disabled(func() bool { return st.Running.Get() })
						ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
							ui.Text(i18n.TPeek("remotes_branchFilterLabel")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
							ui.TextInput(st.FetchBranchFilter).
								Placeholder(i18n.TPeek("remotes_branchFilterPlaceholder")).
								Label("Fetch branch filter").
								Style(s.Width(s.Fill))
						})
					})
				})

				ui.Show(func() bool { return st.Mode.Get() == ModePush }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Text(i18n.TPeek("remotes_pushScope")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Segmented(st.PushScopeIdx, i18n.TPeek("remotes_scopeDefault"), i18n.TPeek("remotes_scopeBookmark"), i18n.TPeek("remotes_scopeTracked"), i18n.TPeek("remotes_scopeAll")).
							FillEqually().
							Label("Push scope").
							Disabled(func() bool { return st.Running.Get() })

						ui.Show(func() bool { return st.PushScopeIdx.Get() == ScopeBookmark }, func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
								ui.Text(i18n.TPeek("remotes_localBookmark")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
								ui.Select(st.SelectedBookmark, st.bookmarkOptions).
									Label("Select bookmark to push").
									Disabled(func() bool { return st.Running.Get() })
							})
						})

						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
							ui.Checkbox(st.PushDeleted, i18n.TPeek("remotes_pushDeleted")).
								Disabled(func() bool { return st.Running.Get() })
							ui.Checkbox(st.AllowEmptyDesc, i18n.TPeek("remotes_allowEmptyDesc")).
								Disabled(func() bool { return st.Running.Get() })
							ui.Checkbox(st.AllowPrivate, i18n.TPeek("remotes_allowPrivate")).
								Disabled(func() bool { return st.Running.Get() })
							ui.Checkbox(st.AllowConflicts, i18n.TPeek("remotes_allowConflicts")).
								Disabled(func() bool { return st.Running.Get() })
						})
					})
				})

				// Behind-remote / move bookmark warning banner.
				ui.Show(func() bool { return st.Mode.Get() == ModePush && st.BehindWarning.Get() != "" }, func() {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Gap(8),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Background(theme.WarnBannerBG),
						s.BorderWidth(1),
						s.BorderColor(theme.WarnBannerBorder),
						s.Radius(6),
					).Children(func() {
						ui.Text(st.BehindWarning.Get).Style(s.FontSize(12), s.TextColor(theme.WarnBannerText), s.Grow(1), s.Width(s.Fill))
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.Button(i18n.TPeek("remotes_fetchFirst")).Style(s.Padding(3, 8), s.FontSize(11)).
								Disabled(func() bool { return st.Running.Get() }).
								OnClick(st.FetchFirst)
							if st.OnMoveBookmark != nil {
								ui.Show(func() bool { return strings.TrimSpace(st.SelectedBookmark.Get()) != "" }, func() {
									ui.Button(i18n.TPeek("remotes_moveBookmarkWC")).Style(s.Padding(3, 8), s.FontSize(11)).
										Disabled(func() bool { return st.Running.Get() }).
										OnClick(func() {
											if bm := strings.TrimSpace(st.SelectedBookmark.Peek()); bm != "" {
												st.OnMoveBookmark(bm, "@")
											}
										})
								})
							}
						})
					})
				})

				// Dry-run preview box in Push mode.
				ui.Show(func() bool {
					return st.Mode.Get() == ModePush && (st.PreviewLoading.Get() || st.PreviewText.Get() != "")
				}, func() {
					ui.Column().Style(
						s.Width(s.Fill),
						s.MaxHeight(130),
						s.Overflow(s.Scroll),
						s.Padding(8, 10),
						s.Gap(4),
						s.Background(s.Palette.Background),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Radius(6),
					).Children(func() {
						ui.Text(i18n.TPeek("remotes_dryRunPreview")).Style(s.FontSize(11), s.FontWeight(s.Semibold))
						ui.Text(func() string {
							if st.PreviewLoading.Get() {
								return i18n.T("remotes_runningDryRun")
							}
							return st.PreviewText.Get()
						}).Style(theme.MonoSmall)
					})
				})

				// Progress bar and streaming stderr output.
				ui.Show(func() bool {
					return st.Running.Get() || len(st.LogLines.Get()) > 0
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.ProgressBar(st.Progress.Get).Style(s.Width(s.Fill))
						ui.Column().Style(
							s.Width(s.Fill),
							s.Height(90),
							s.Overflow(s.Scroll),
							s.Padding(6, 10),
							s.Gap(2),
							s.Background(s.Palette.Background),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							s.Radius(6),
						).Children(func() {
							ui.Dynamic(func() {
								_ = i18n.Current()
								lines := st.LogLines.Get()
								if len(lines) == 0 {
									ui.Text(i18n.TPeek("remotes_waitingOutput")).Style(theme.MutedSmall)
									return
								}
								for _, line := range lines {
									ui.Text(line).Style(theme.MonoSmall)
								}
							})
						})
					})
				})
			})

			// Error & Smart Push Refusal Banner (always visible above footer).
			ui.Show(func() bool { return st.ErrMsg.Get() != "" }, func() {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Gap(6),
					s.Background(theme.BadgeConflictBG),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Danger),
					s.Radius(6),
				).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxHeight(64), s.Overflow(s.Scroll)).Children(func() {
						ui.Text(st.ErrMsg.Get).Style(s.FontSize(12), s.TextColor(theme.DangerBannerText))
					})
					ui.Dynamic(func() {
						_ = i18n.Current()
						ref := st.Refusal.Get()
						switch ref.Kind {
						case RefusalEmptyDesc:
							ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Button(i18n.TPeek("remotes_pushEmptyDescBtn")).
									Style(s.Padding(3, 10), s.FontSize(11), s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)).
									Disabled(func() bool { return st.Running.Get() }).
									OnClick(st.ApplyAllowEmptyDescAndPush)
								ui.Button(i18n.TPeek("remotes_describeFirst")).
									Style(s.Padding(3, 10), s.FontSize(11)).
									OnClick(func() {
										st.Open.Set(false)
										if st.OnDescribeCommit != nil {
											st.OnDescribeCommit(ref.CommitID)
										}
									})
							})
						case RefusalPrivate:
							ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
								if ref.CommitID != "" && st.OnSelectCommit != nil {
									ui.Button(i18n.TPeek("remotes_inspectCommit")).Style(s.Padding(3, 10), s.FontSize(11)).OnClick(func() {
										st.Open.Set(false)
										st.OnSelectCommit(ref.CommitID)
									})
								}
								ui.Button(i18n.TPeek("remotes_pushPrivateBtn")).
									Style(s.Padding(3, 10), s.FontSize(11)).
									Disabled(func() bool { return st.Running.Get() }).
									OnClick(st.ApplyAllowPrivateAndPush)
							})
						case RefusalConflicts:
							ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
								if ref.CommitID != "" && st.OnSelectCommit != nil {
									ui.Button(i18n.TPeek("remotes_inspectCommit")).Style(s.Padding(3, 10), s.FontSize(11)).OnClick(func() {
										st.Open.Set(false)
										st.OnSelectCommit(ref.CommitID)
									})
								}
								ui.Button(i18n.TPeek("remotes_pushConflictsBtn")).
									Style(s.Padding(3, 10), s.FontSize(11)).
									Disabled(func() bool { return st.Running.Get() }).
									OnClick(st.ApplyAllowConflictsAndPush)
							})
						case RefusalBehindOrRejected:
							ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
								ui.Button(i18n.TPeek("remotes_fetchFirst")).
									Style(s.Padding(3, 10), s.FontSize(11), s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)).
									Disabled(func() bool { return st.Running.Get() }).
									OnClick(st.FetchFirst)
							})
						}
					})
				})
			})

			// Footer actions.
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return st.Running.Get() || st.PreviewLoading.Get() }, func() {
					ui.Button(i18n.TPeek("common_cancel")).Style(s.Padding(4, 12)).OnClick(func() {
						st.CancelActive()
					})
				})
				ui.Show(func() bool { return !st.Running.Get() && !st.PreviewLoading.Get() }, func() {
					ui.Button(i18n.TPeek("common_done")).Style(s.Padding(4, 12)).OnClick(func() {
						st.Open.Set(false)
					})
				})

				ui.Show(func() bool { return st.Mode.Get() == ModeFetch }, func() {
					ui.Button(i18n.TPeek("remotes_startFetch")).Style(
						s.Padding(4, 14),
						s.Background(s.Palette.Accent),
						s.TextColor(s.Palette.AccentText),
						s.Radius(5),
					).Disabled(func() bool { return st.Running.Get() }).OnClick(st.TriggerFetch)
				})

				ui.Show(func() bool { return st.Mode.Get() == ModePush }, func() {
					ui.Row().Style(s.Gap(8)).Children(func() {
						ui.Button(i18n.TPeek("remotes_previewPush")).Style(s.Padding(4, 12)).
							Disabled(func() bool { return st.Running.Get() || st.PreviewLoading.Get() }).
							OnClick(st.TriggerPreviewPush)
						ui.Button(i18n.TPeek("remotes_confirmPush")).Style(
							s.Padding(4, 14),
							s.Background(s.Palette.Accent),
							s.TextColor(s.Palette.AccentText),
							s.Radius(5),
						).Disabled(func() bool { return st.Running.Get() || st.PreviewLoading.Get() }).
							OnClick(st.TriggerConfirmPush)
					})
				})
			})
		})
	})
}

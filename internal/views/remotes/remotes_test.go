package remotes_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/remotes"
)

func TestParseProgressPercentAndRefusalHelpers(t *testing.T) {
	if pct, ok := remotes.ParseProgressPercent("Receiving objects:  42% (10/24)"); !ok || pct != 0.42 {
		t.Fatalf("ParseProgressPercent(42%%) = (%v, %v), want (0.42, true)", pct, ok)
	}
	if pct, ok := remotes.ParseProgressPercent("Enumerating objects: 100%, done."); !ok || pct != 1.0 {
		t.Fatalf("ParseProgressPercent(100%%) = (%v, %v), want (1.0, true)", pct, ok)
	}
	if _, ok := remotes.ParseProgressPercent("Dry-run requested, not pushing."); ok {
		t.Fatal("expected false for line without percentage")
	}

	emptyErr := &jj.CLIError{
		Kind:   jj.ErrEmptyDescriptionPush,
		Stderr: "Error: Won't push commit dc32ac0f6e26 since it has no description\nHint: Rejected commit: tzsokrxm dc32ac0f main | (no description set)",
	}
	ref := remotes.ClassifyPushRefusal(emptyErr, emptyErr.Stderr)
	if ref.Kind != remotes.RefusalEmptyDesc || ref.CommitID != "dc32ac0f6e26" {
		t.Fatalf("RefusalEmptyDesc = %+v, want Kind=RefusalEmptyDesc CommitID=dc32ac0f6e26", ref)
	}

	privRef := remotes.ClassifyPushRefusal(errors.New("exit 1"), "Error: Won't push commit f1dc6b6464c7 since it is private\nHint: Rejected commit: xypmwroz f1dc6b64 main* | priv")
	if privRef.Kind != remotes.RefusalPrivate || privRef.CommitID != "f1dc6b6464c7" {
		t.Fatalf("RefusalPrivate = %+v", privRef)
	}

	confRef := remotes.ClassifyPushRefusal(errors.New("exit 1"), "Error: Won't push commit ed7db340d842 since it has conflicts\nHint: Rejected commit: qoxrlmox ed7db340 cf | (conflict)")
	if confRef.Kind != remotes.RefusalConflicts || confRef.CommitID != "ed7db340d842" {
		t.Fatalf("RefusalConflicts = %+v", confRef)
	}

	behindRef := remotes.ClassifyPushRefusal(errors.New("exit 1"), "Error: Refused to push: bookmark main@origin unexpectedly moved on remote (non-fast-forward)")
	if behindRef.Kind != remotes.RefusalBehindOrRejected {
		t.Fatalf("RefusalBehindOrRejected = %+v", behindRef)
	}

	ahead := 2
	behindBms := remotes.DetectBehindBookmarks("origin", []jj.BookmarkRef{
		{Name: "main", Remote: "origin", Tracked: true, Synced: false, AheadCount: &ahead},
		{Name: "feat", Remote: "upstream", Tracked: true, Synced: false, AheadCount: &ahead},
		{Name: "coloc", Remote: "git", Tracked: true, Conflict: true},
	})
	if len(behindBms) != 1 || behindBms[0].Name != "main" {
		t.Fatalf("DetectBehindBookmarks = %+v, want [main@origin]", behindBms)
	}
}

func TestRemotesView_FetchStreamCancel_DryRunAndEmptyDescRefusal(t *testing.T) {
	st := remotes.NewState()
	defer st.Close()

	uiCh := make(chan func(), 64)
	postUI := func(fn func()) {
		if fn != nil {
			uiCh <- fn
		}
	}
	drainUI := func() {
		for {
			select {
			case fn := <-uiCh:
				fn()
			default:
				return
			}
		}
	}

	var (
		mu          sync.Mutex
		fetchArgs   []string
		pushCalls   []jj.GitPushOpts
		describedID string
		canceledCh  = make(chan struct{}, 2)
	)

	st.OnRunFetch = func(args []string, onLine func(string), onDone func(repo.WriteResult)) func() {
		mu.Lock()
		fetchArgs = slices.Clone(args)
		mu.Unlock()
		go func() {
			postUI(func() { onLine("Receiving objects: 25% (1/4)") })
			time.Sleep(20 * time.Millisecond)
			select {
			case <-canceledCh:
				postUI(func() { onDone(repo.WriteResult{Err: context.Canceled}) })
				return
			default:
			}
		}()
		return func() {
			select {
			case canceledCh <- struct{}{}:
			default:
			}
		}
	}

	st.OnRunPushDryRun = func(opts jj.GitPushOpts, onDone func(repo.WriteResult)) func() {
		go func() {
			postUI(func() {
				onDone(repo.WriteResult{
					Res: jj.Result{Stderr: []byte("Changes to push to origin:\n  bookmark: main [add to abc123]\nDry-run requested, not pushing.\n")},
				})
			})
		}()
		return func() {}
	}

	st.OnRunPush = func(opts jj.GitPushOpts, onLine func(string), onDone func(repo.WriteResult)) func() {
		mu.Lock()
		pushCalls = append(pushCalls, opts)
		mu.Unlock()
		go func() {
			if !opts.AllowEmptyDescription {
				stderr := "Error: Won't push commit deadbeef1234 since it has no description\nHint: Rejected commit: qqqq deadbeef main | (no description set)"
				postUI(func() {
					onDone(repo.WriteResult{
						Res: jj.Result{Stderr: []byte(stderr)},
						Err: jj.ClassifyError([]string{"git", "push"}, 1, stderr),
					})
				})
				return
			}
			postUI(func() {
				onLine("Writing objects: 100% (3/3), done.")
				onDone(repo.WriteResult{Res: jj.Result{Stderr: []byte("Done\n")}})
			})
		}()
		return func() {}
	}
	st.OnDescribeCommit = func(commitID string) {
		mu.Lock()
		describedID = commitID
		mu.Unlock()
	}

	tt := ui.NewTester(func() { remotes.View(st) }, 900, 700)
	t.Cleanup(tt.Close)
	pumpUntil := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			drainUI()
			tt.Frame()
			if cond() {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		drainUI()
		tt.Frame()
		if !cond() {
			t.Fatalf("timed out waiting for %s (texts=%v)", desc, tt.Texts())
		}
	}

	st.OpenForFetch([]jj.GitRemote{{Name: "origin", URL: "/tmp/bare.git"}}, []jj.BookmarkRef{{Name: "main", Present: true}})
	tt.Frame()
	if !tt.HasText("Git Fetch") {
		t.Fatalf("expected Git Fetch dialog, texts=%v", tt.Texts())
	}

	if err := tt.Click("Start Fetch"); err != nil {
		t.Fatalf("Click Start Fetch: %v", err)
	}
	pumpUntil("streamed progress line", func() bool {
		return tt.HasText("Receiving objects: 25% (1/4)")
	})
	if st.Progress.Peek() != 0.25 {
		t.Fatalf("Progress = %v, want 0.25", st.Progress.Peek())
	}

	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("Click Cancel: %v", err)
	}
	pumpUntil("Running=false after Cancel", func() bool {
		return !st.Running.Peek()
	})
	mu.Lock()
	gotFetchArgs := slices.Clone(fetchArgs)
	mu.Unlock()
	if !reflect.DeepEqual(gotFetchArgs, []string{"git", "fetch", "--remote", "origin"}) {
		t.Fatalf("fetch args = %v, want [git fetch --remote origin]", gotFetchArgs)
	}

	// Switch to Push mode, run --dry-run, then Confirm Push -> empty description refusal -> retry with --allow-empty-description.
	if err := tt.Click("Push"); err != nil {
		t.Fatalf("Click Push mode segment: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Preview Push (--dry-run)"); err != nil {
		t.Fatalf("Click Preview Push: %v", err)
	}
	pumpUntil("dry-run preview text", func() bool {
		return tt.HasText("Dry-run requested, not pushing.")
	})

	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push: %v", err)
	}
	pumpUntil("empty description refusal smart actions", func() bool {
		return tt.HasText("Push with --allow-empty-description") && tt.HasText("Describe first")
	})

	if err := tt.Click("Describe first"); err != nil {
		t.Fatalf("Click Describe first: %v", err)
	}
	tt.Frame()
	mu.Lock()
	gotDescribed := describedID
	mu.Unlock()
	if gotDescribed != "deadbeef1234" {
		t.Fatalf("OnDescribeCommit = %q, want deadbeef1234", gotDescribed)
	}

	// Re-trigger empty description refusal and choose "Push with --allow-empty-description".
	st.OpenForPush([]jj.GitRemote{{Name: "origin", URL: "/tmp/bare.git"}}, []jj.BookmarkRef{{Name: "main", Present: true}})
	tt.Frame()
	if err := tt.Click("Confirm Push"); err != nil {
		t.Fatalf("Click Confirm Push 2: %v", err)
	}
	pumpUntil("empty description smart button 2", func() bool {
		return tt.HasText("Push with --allow-empty-description")
	})
	if err := tt.Click("Push with --allow-empty-description"); err != nil {
		t.Fatalf("Click Push with --allow-empty-description: %v", err)
	}
	pumpUntil("clean push stream finish", func() bool {
		return tt.HasText("Writing objects: 100% (3/3), done.")
	})
	if st.ErrMsg.Peek() != "" {
		t.Fatalf("expected clean push after --allow-empty-description, err=%q", st.ErrMsg.Peek())
	}
	mu.Lock()
	lastPush := pushCalls[len(pushCalls)-1]
	mu.Unlock()
	if !lastPush.AllowEmptyDescription || !reflect.DeepEqual(lastPush.Bookmarks, []string{"main"}) {
		t.Fatalf("unexpected final push opts: %+v", lastPush)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked elements in remotes dialog: %v", u)
	}
}

package views_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
	"github.com/egoist/mygo/ui"
)

type rbFakeRunner struct {
	mu      sync.Mutex
	rows    []jj.CommitNode
	writes  [][]string
	revsets []string
}

func rbFlagVal(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func (r *rbFakeRunner) Read(_ context.Context, args ...string) (jj.Result, error) {
	if len(args) == 0 {
		return jj.Result{}, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	switch findSubcmd(args) {
	case "log":
		if slices.Contains(args, "--no-graph") {
			tmpl := rbFlagVal(args, "-T")
			rev := rbFlagVal(args, "-r")
			if strings.Contains(tmpl, `commit_id ++ "\n"`) {
				r.revsets = append(r.revsets, rev)
				switch {
				case strings.HasPrefix(rev, "roots(immutable_heads().."):
					return jj.Result{Stdout: []byte("c111\nc222\nc333\nc444\n")}, nil
				case strings.HasSuffix(rev, "::"):
					return jj.Result{Stdout: []byte("c111\nc222\nc333\n")}, nil
				default:
					return jj.Result{Stdout: []byte("c111\n")}, nil
				}
			}
			for _, n := range r.rows {
				if n.CommitID == rev || rev == "@" && n.WC {
					det := jj.CommitDetails{
						CommitID:    n.CommitID,
						ChangeID:    n.ChangeID,
						Subject:     n.Subject,
						Description: n.Subject + "\n",
						Author:      n.Author,
						Committer:   n.Author,
						ChangeShort: n.ChangeShort,
						CommitShort: n.CommitShort,
						WC:          n.WC,
						Parents:     n.Parents,
					}
					b, _ := json.Marshal(det)
					return jj.Result{Stdout: b}, nil
				}
			}
			return jj.Result{Stdout: []byte("{}")}, nil
		}

		var out strings.Builder
		for _, n := range r.rows {
			b, _ := json.Marshal(n)
			out.WriteString("o  \x1f")
			out.Write(b)
			out.WriteByte('\n')
		}
		return jj.Result{Stdout: []byte(out.String())}, nil

	case "op":
		return jj.Result{Stdout: []byte("op000001\n")}, nil

	default:
		return jj.Result{}, nil
	}
}

func (r *rbFakeRunner) Write(_ context.Context, args ...string) (jj.Result, error) {
	r.mu.Lock()
	r.writes = append(r.writes, slices.Clone(args))
	r.mu.Unlock()
	return jj.Result{Command: "jj " + strings.Join(args, " ")}, nil
}

func (r *rbFakeRunner) Stream(ctx context.Context, fn jj.StreamFunc, args ...string) (jj.Result, error) {
	res, err := r.Read(ctx, args...)
	if err != nil {
		return res, err
	}
	if fn != nil {
		for _, line := range strings.Split(strings.TrimSuffix(string(res.Stdout), "\n"), "\n") {
			if line == "" {
				continue
			}
			if err := fn([]byte(line)); err != nil {
				return res, err
			}
		}
	}
	return res, nil
}

func (r *rbFakeRunner) lastWrite() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.writes) == 0 {
		return nil
	}
	return r.writes[len(r.writes)-1]
}

func (r *rbFakeRunner) writeCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.writes)
}

func TestWorkspace_RebaseDialogModesDestinationsAndPreview(t *testing.T) {
	wsDir := t.TempDir()
	jjRepoDir := filepath.Join(wsDir, ".jj", "repo")
	if err := os.MkdirAll(filepath.Join(jjRepoDir, "op_store"), 0o755); err != nil {
		t.Fatal(err)
	}

	c1 := "1111111111111111"
	c2 := "2222222222222222"
	c3 := "3333333333333333"

	runner := &rbFakeRunner{
		rows: []jj.CommitNode{
			{
				CommitID:    c1,
				ChangeID:    "aaaaaaaa",
				Subject:     "top work",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "aaa", Rest: "aaaaa"},
				CommitShort: jj.Shortest{Prefix: "1111", Rest: "1111"},
				WC:          true,
				Parents:     []string{c2},
			},
			{
				CommitID:    c2,
				ChangeID:    "bbbbbbbb",
				Subject:     "middle feature",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "bbb", Rest: "bbbbb"},
				CommitShort: jj.Shortest{Prefix: "2222", Rest: "2222"},
				Parents:     []string{c3},
			},
			{
				CommitID:    c3,
				ChangeID:    "cccccccc",
				Subject:     "base target",
				Author:      jj.Signature{Name: "Test", Email: "test@example.com"},
				ChangeShort: jj.Shortest{Prefix: "ccc", Rest: "ccccc"},
				CommitShort: jj.Shortest{Prefix: "3333", Rest: "3333"},
			},
		},
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  jj.WorkspaceLayout{WorkspaceRoot: wsDir, RepoDir: jjRepoDir},
		Version: jj.Version{Major: 0, Minor: 48, Patch: 0, Raw: "jj 0.48.0"},
		Runner:  runner,
	})
	m := workspace.NewModel(svc, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc.Close()
	})

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	m.Refresh()
	pumpFramesUntil(t, tt, 3*time.Second, func() bool {
		return len(m.RawRows.Peek()) == 3 && m.SelectedCommitID.Peek() == c1
	}, "initial 3-row load")

	// Open Rebase modal via 'R' (Shift+R) key on Revisions list.
	if err := tt.Focus("Revisions"); err != nil {
		t.Fatalf("Focus Revisions: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyR)
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return tt.HasText("Rebase Revisions") && tt.HasText("Will move 1 revision(s)")
	}, "Rebase dialog opens with initial 1-revision preview")

	if !tt.HasText("newest-first") {
		t.Fatalf("expected newest-first ordering guidance in dialog, texts=%v", tt.Texts())
	}

	// Switch to With Descendants (-s) -> live preview updates to 3 revision(s).
	if err := tt.Click("With Descendants (-s)"); err != nil {
		t.Fatalf("Click -s segment: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return tt.HasText("Will move 3 revision(s)")
	}, "-s preview count")

	// Switch to Branch (-b) -> live preview updates to 4 revision(s).
	if err := tt.Click("Branch (-b)"); err != nil {
		t.Fatalf("Click -b segment: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return tt.HasText("Will move 4 revision(s)")
	}, "-b preview count")

	// Select After (-A), click destination chip bbbbbbbb, toggle --skip-emptied, Confirm Rebase.
	if err := tt.Click("After (-A)"); err != nil {
		t.Fatalf("Click After (-A): %v", err)
	}
	if err := tt.Click("Pick destination bbbbbbbb"); err != nil {
		t.Fatalf("Click destination chip bbbbbbbb: %v", err)
	}
	if err := tt.Click("Skip emptied revisions (--skip-emptied)"); err != nil {
		t.Fatalf("Click --skip-emptied checkbox: %v", err)
	}
	prevWrites := runner.writeCount()
	if err := tt.Click("Confirm Rebase"); err != nil {
		t.Fatalf("Click Confirm Rebase: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "rebase -b -A --skip-emptied write")
	if got, want := runner.lastWrite(), []string{"rebase", "-b", c1, "-A", c2, "--skip-emptied"}; !slices.Equal(got, want) {
		t.Fatalf("rebase args = %v, want %v", got, want)
	}

	// Verify context menu "Rebase…" opens the dialog too and submit -r -B via typed revset.
	if err := tt.RightClick("top work"); err != nil {
		t.Fatalf("RightClick top work: %v", err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rebase…"); err != nil {
		t.Fatalf("ChooseMenuItem Rebase…: %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return tt.HasText("Rebase Revisions")
	}, "Rebase dialog from context menu")
	if err := tt.Click("Before (-B)"); err != nil {
		t.Fatalf("Click Before (-B): %v", err)
	}
	if err := tt.Focus("Rebase destination"); err != nil {
		t.Fatalf("Focus Rebase destination: %v", err)
	}
	tt.Type("trunk()")
	tt.Frame()
	prevWrites = runner.writeCount()
	if err := tt.Click("Confirm Rebase"); err != nil {
		t.Fatalf("Click Confirm Rebase (-r -B): %v", err)
	}
	pumpFramesUntil(t, tt, 2*time.Second, func() bool {
		return runner.writeCount() > prevWrites
	}, "rebase -r -B write")
	if got, want := runner.lastWrite(), []string{"rebase", "-r", c1, "-B", "trunk()"}; !slices.Equal(got, want) {
		t.Fatalf("rebase (-r -B) args = %v, want %v", got, want)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
}

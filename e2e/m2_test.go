package e2e_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/app"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	"github.com/M1n-74316D65/jj-cliente/internal/repo"
	"github.com/M1n-74316D65/jj-cliente/internal/views/workspace"
	"github.com/egoist/mygo/ui"
)

func TestE2E_M2_DescribeLiteralAndCRLF(t *testing.T) {
	jjBin, _ := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)
	mustWriteFile(t, filepath.Join(repoDir, "note.txt"), "hello\n")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	runner := &jj.ExecRunner{Bin: jjBin, Repo: repoDir}
	verOut, err := runner.Read(ctx, "--version")
	if err != nil {
		t.Fatalf("jj --version: %v", err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatalf("ParseVersion(%q): %v", string(verOut.Stdout), err)
	}

	res, err := runner.Read(ctx, jj.LogArgs("@", 1, jj.ListTemplate(ver))...)
	if err != nil {
		t.Fatalf("initial log @: %v", err)
	}
	rows, err := jj.ParseLog([]byte(res.Stdout))
	if err != nil || len(rows) != 1 {
		t.Fatalf("ParseLog initial @: rows=%d err=%v", len(rows), err)
	}
	changeID := rows[0].ChangeID
	commitID := rows[0].CommitID

	want := "Header CRLF\r\nJJ: keep this literal\r\nBody line 2\r\nJJ: also literal"
	if _, err := runner.WriteStdin(ctx, []byte(want), jj.DescribeStdinArgs(commitID)...); err != nil {
		t.Fatalf("WriteStdin describe: %v", err)
	}

	detRes, err := runner.Read(ctx, "log", "-r", "change_id("+changeID+")", "--no-graph", "-T", jj.DetailsTemplate(ver))
	if err != nil {
		t.Fatalf("details read after describe: %v", err)
	}
	det, err := jj.ParseDetails([]byte(detRes.Stdout))
	if err != nil {
		t.Fatalf("ParseDetails: %v (raw=%q)", err, detRes.Stdout)
	}

	got := strings.TrimSuffix(det.Description, "\n")
	if !strings.Contains(got, "JJ: keep this literal") || !strings.Contains(got, "JJ: also literal") {
		t.Fatalf("jj describe stripped JJ: literal lines! got=%q", det.Description)
	}
	if !strings.Contains(det.Description, "\r\n") {
		t.Fatalf("jj describe did not preserve CRLF! got=%q", det.Description)
	}
	if strings.TrimSuffix(got, "\r") != "Header CRLF\r\nJJ: keep this literal\r\nBody line 2\r\nJJ: also literal" && got != want {
		t.Fatalf("unexpected description round-trip:\nwant: %q\ngot:  %q", want, det.Description)
	}
}

func TestE2E_M2_RevisionMutations(t *testing.T) {
	jjBin, _ := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	runner := &jj.ExecRunner{Bin: jjBin, Repo: repoDir}
	verOut, err := runner.Read(ctx, "--version")
	if err != nil {
		t.Fatalf("jj --version: %v", err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatalf("ParseVersion: %v", err)
	}

	commitByDesc := func(desc string) jj.LogRow {
		t.Helper()
		res, err := runner.Read(ctx, jj.LogArgs(`description(substring:"`+desc+`")`, 10, jj.ListTemplate(ver))...)
		if err != nil {
			t.Fatalf("log %q: %v", desc, err)
		}
		rows, err := jj.ParseLog(res.Stdout)
		if err != nil || len(rows) == 0 {
			t.Fatalf("expected commit matching %q, rows=%d err=%v (out=%q)", desc, len(rows), err, string(res.Stdout))
		}
		return rows[0]
	}

	// Build base -> c1 -> c2 and sibling b1 on top of base.
	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "base\n")
	if _, err := runner.Write(ctx, jj.CommitArgs("base")...); err != nil {
		t.Fatalf("commit base: %v", err)
	}
	baseRow := commitByDesc("base")

	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "v1\n")
	if _, err := runner.Write(ctx, jj.CommitArgs("c1")...); err != nil {
		t.Fatalf("commit c1: %v", err)
	}
	c1 := commitByDesc("c1")

	mustWriteFile(t, filepath.Join(repoDir, "f.txt"), "v2\n")
	mustWriteFile(t, filepath.Join(repoDir, "extra.txt"), "extra\n")
	if _, err := runner.Write(ctx, jj.CommitArgs("c2")...); err != nil {
		t.Fatalf("commit c2: %v", err)
	}
	c2 := commitByDesc("c2")

	// Branch b1 off base with an unrelated file so merging is conflict-free.
	if _, err := runner.Write(ctx, jj.NewArgs([]string{baseRow.CommitID}, nil, nil, "b1", false)...); err != nil {
		t.Fatalf("new b1: %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "branch.txt"), "b1\n")
	b1 := commitByDesc("b1")

	// 1. New merge of c2 + b1.
	if _, err := runner.Write(ctx, jj.NewArgs([]string{c2.CommitID, b1.CommitID}, nil, nil, "merge-c2-b1", false)...); err != nil {
		t.Fatalf("new merge: %v", err)
	}
	mergeRow := commitByDesc("merge-c2-b1")
	if len(mergeRow.Parents) != 2 {
		t.Fatalf("merge parents = %v, want 2 parents", mergeRow.Parents)
	}

	// 2. Restore f.txt in c2 from its parent c1.
	if _, err := runner.Write(ctx, jj.RestoreArgs(c1.CommitID, c2.CommitID, "f.txt")...); err != nil {
		t.Fatalf("restore from parent: %v", err)
	}
	c2Updated := commitByDesc("c2")
	fileRes, err := runner.Read(ctx, "file", "show", "-r", c2Updated.CommitID, "f.txt")
	if err != nil {
		t.Fatalf("file show f.txt on c2: %v", err)
	}
	if strings.TrimSpace(string(fileRes.Stdout)) != "v1" {
		t.Fatalf("restored f.txt = %q, want %q", string(fileRes.Stdout), "v1")
	}

	// 3. Edit c2Updated and create child + squash into c2.
	if _, err := runner.Write(ctx, jj.EditArgs(c2Updated.CommitID)...); err != nil {
		t.Fatalf("edit c2: %v", err)
	}
	if _, err := runner.Write(ctx, jj.NewArgs([]string{"@"}, nil, nil, "sq-child", false)...); err != nil {
		t.Fatalf("new sq-child: %v", err)
	}
	mustWriteFile(t, filepath.Join(repoDir, "sq.txt"), "sq\n")
	sqRow := commitByDesc("sq-child")
	if _, err := runner.Write(ctx, jj.SquashArgs([]string{sqRow.CommitID}, "", "c2-squashed", false, false)...); err != nil {
		t.Fatalf("squash into parent: %v", err)
	}
	c2Squashed := commitByDesc("c2-squashed")

	// 4. Duplicate b1 (refreshing b1's current commit_id via log), then abandon one duplicate.
	b1Now := commitByDesc("b1")
	if _, err := runner.Write(ctx, jj.DuplicateArgs([]string{b1Now.CommitID}, nil, nil, nil)...); err != nil {
		t.Fatalf("duplicate b1: %v", err)
	}
	dupList, err := runner.Read(ctx, jj.LogArgs(`description(substring:"b1")`, 10, jj.ListTemplate(ver))...)
	if err != nil {
		t.Fatalf("log duplicated b1: %v", err)
	}
	dupRows, _ := jj.ParseLog(dupList.Stdout)
	if len(dupRows) < 2 {
		t.Fatalf("expected 2 commits with description b1 after duplicate, got %d", len(dupRows))
	}
	if _, err := runner.Write(ctx, jj.AbandonArgs(dupRows[0].CommitID)...); err != nil {
		t.Fatalf("abandon duplicate: %v", err)
	}

	// 5. Parallelize a 2-commit chain (p1 -> p2 off c2Squashed), then simplify-parents.
	if _, err := runner.Write(ctx, jj.NewArgs([]string{c2Squashed.CommitID}, nil, nil, "p1", false)...); err != nil {
		t.Fatalf("new p1: %v", err)
	}
	p1 := commitByDesc("p1")
	if _, err := runner.Write(ctx, jj.NewArgs([]string{p1.CommitID}, nil, nil, "p2", false)...); err != nil {
		t.Fatalf("new p2: %v", err)
	}
	p2 := commitByDesc("p2")
	if _, err := runner.Write(ctx, jj.ParallelizeArgs(p1.CommitID, p2.CommitID)...); err != nil {
		t.Fatalf("parallelize p1 p2: %v", err)
	}
	p2After := commitByDesc("p2")
	if len(p2After.Parents) != 1 || p2After.Parents[0] != c2Squashed.CommitID {
		t.Fatalf("p2 parents after parallelize = %v, want [%s]", p2After.Parents, c2Squashed.CommitID)
	}

	// 6. Simplify parents on merge-p1-p2 (redundant edge p1+base -> drops base).
	b1Clean := commitByDesc("b1")
	c2Clean := commitByDesc("c2-squashed")
	if _, err := runner.Write(ctx, jj.NewArgs([]string{b1Clean.CommitID, c2Clean.CommitID, baseRow.CommitID}, nil, nil, "merge-simp", false)...); err != nil {
		t.Fatalf("new redundant merge: %v", err)
	}
	simpRow := commitByDesc("merge-simp")
	if _, err := runner.Write(ctx, jj.SimplifyParentsArgs(simpRow.CommitID)...); err != nil {
		t.Fatalf("simplify-parents: %v", err)
	}
	simpAfter := commitByDesc("merge-simp")
	if len(simpAfter.Parents) != 2 {
		t.Fatalf("parents after simplify-parents = %v, want 2 (redundant ancestor removed)", simpAfter.Parents)
	}

	// 7. Revert c1 onto @.
	c1Now := commitByDesc("c1")
	if _, err := runner.Write(ctx, jj.RevertArgs([]string{c1Now.CommitID}, []string{"@"}, nil, nil)...); err != nil {
		t.Fatalf("revert c1 onto @: %v", err)
	}
	if res, err := runner.Read(ctx, jj.LogArgs(`description(substring:"Revert")`, 5, jj.ListTemplate(ver))...); err != nil {
		t.Fatalf("check revert commit: %v", err)
	} else {
		revRows, _ := jj.ParseLog(res.Stdout)
		if len(revRows) == 0 {
			t.Fatalf("expected revert commit in log, got none")
		}
	}
}

func TestE2E_M2_DivergenceConverge(t *testing.T) {
	jjBin, _ := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	repoDir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, repoDir)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	runner := &jj.ExecRunner{Bin: jjBin, Repo: repoDir}
	verOut, err := runner.Read(ctx, "--version")
	if err != nil {
		t.Fatalf("jj --version: %v", err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatalf("ParseVersion: %v", err)
	}

	// Create base change, record divOp, then diverge: one side modifies file_a.txt
	// while keeping the original description, and concurrent op changes description.
	mustWriteFile(t, filepath.Join(repoDir, "file_a.txt"), "base\n")
	if _, err := runner.Write(ctx, jj.NewArgs([]string{"@"}, nil, nil, "div-init", false)...); err != nil {
		t.Fatalf("new div-init: %v", err)
	}
	divOp := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "op", "log", "--no-graph", "-n", "1", "-T", "id"))
	divChange := strings.TrimSpace(runRawJJ(t, jjBin, repoDir, "log", "--no-graph", "-r", "@", "-T", "change_id"))

	mustWriteFile(t, filepath.Join(repoDir, "file_a.txt"), "from-branch-a\n")
	if _, err := runner.Write(ctx, "status"); err != nil {
		t.Fatalf("snapshot copy A: %v", err)
	}
	runRawJJ(t, jjBin, repoDir, "--at-op", divOp, "describe", "-m", "div-converged-desc")
	if _, err := runner.Write(ctx, "status"); err != nil {
		t.Fatalf("resolve concurrent ops: %v", err)
	}

	// Verify 2 divergent copies exist and interdiff sees file_a.txt change.
	logRes, err := runner.Read(ctx, jj.LogArgs("change_id("+divChange+")", 10, jj.ListTemplate(ver))...)
	if err != nil {
		t.Fatalf("log divergent copies: %v", err)
	}
	copies, err := jj.ParseLog(logRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog copies: %v", err)
	}
	if len(copies) != 2 || !copies[0].Divergent || !copies[1].Divergent {
		t.Fatalf("expected 2 divergent copies for %s, got %+v", divChange, copies)
	}

	idRes, err := runner.Read(ctx, jj.InterdiffArgs(copies[0].CommitID, copies[1].CommitID)...)
	if err != nil {
		t.Fatalf("interdiff divergent copies: %v", err)
	}
	if !strings.Contains(string(idRes.Stdout), "from-branch-a") {
		t.Fatalf("expected interdiff to contain from-branch-a, got:\n%s", string(idRes.Stdout))
	}

	// Converge via ConvergeArgs and verify only 1 non-divergent copy remains.
	if _, err := runner.Write(ctx, jj.ConvergeArgs(divChange)...); err != nil {
		t.Fatalf("converge %s: %v", divChange, err)
	}
	afterRes, err := runner.Read(ctx, jj.LogArgs("change_id("+divChange+")", 10, jj.ListTemplate(ver))...)
	if err != nil {
		t.Fatalf("log after converge: %v", err)
	}
	afterRows, err := jj.ParseLog(afterRes.Stdout)
	if err != nil {
		t.Fatalf("ParseLog after converge: %v", err)
	}
	if len(afterRows) != 1 || afterRows[0].Divergent {
		t.Fatalf("expected 1 non-divergent commit after converge, got %+v", afterRows)
	}
}

func TestE2E_M2_BookmarksAndConflictResolution(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	dir := filepath.Join(tmpRoot, "repo")
	remoteDir := filepath.Join(tmpRoot, "remote.git")
	initColocatedJJ(t, jjBin, dir)
	runGit(t, gitBin, tmpRoot, "init", "--bare", remoteDir)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runner := &jj.ExecRunner{Bin: jjBin, Repo: dir}
	verOut, err := runner.Read(ctx, "--version")
	if err != nil {
		t.Fatal(err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatal(err)
	}

	// Create base and two commits s1, s2.
	mustWriteFile(t, filepath.Join(dir, "base.txt"), "base\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "base")

	mustWriteFile(t, filepath.Join(dir, "s1.txt"), "s1\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "s1")

	baseID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"base")`, "-T", "commit_id"))
	s1ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"s1")`, "-T", "commit_id"))

	runRawJJ(t, jjBin, dir, "new", baseID)
	mustWriteFile(t, filepath.Join(dir, "s2.txt"), "s2\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "s2")
	s2ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"s2")`, "-T", "commit_id"))

	// Create, move, rename, delete CRUD cycle via jj args helpers.
	if _, err := runner.Write(ctx, jj.BookmarkCreateArgs(baseID, "bm-crud")...); err != nil {
		t.Fatalf("BookmarkCreateArgs failed: %v", err)
	}
	if _, err := runner.Write(ctx, jj.BookmarkMoveArgs("", s1ID, "bm-crud")...); err != nil {
		t.Fatalf("BookmarkMoveArgs failed: %v", err)
	}
	if _, err := runner.Write(ctx, jj.BookmarkRenameArgs("bm-crud", "bm-renamed", false)...); err != nil {
		t.Fatalf("BookmarkRenameArgs failed: %v", err)
	}
	if _, err := runner.Write(ctx, jj.BookmarkDeleteArgs("bm-renamed")...); err != nil {
		t.Fatalf("BookmarkDeleteArgs failed: %v", err)
	}

	// Create real bookmark conflict with [nil, &h1, ...] by deleting remote branch while moving locally.
	if _, err := runner.Write(ctx, jj.BookmarkCreateArgs(baseID, "topic")...); err != nil {
		t.Fatal(err)
	}
	runRawJJ(t, jjBin, dir, "git", "remote", "add", "origin", remoteDir)
	runRawJJ(t, jjBin, dir, "git", "push", "--bookmark", "topic")
	if _, err := runner.Write(ctx, jj.BookmarkSetArgs(s1ID, "topic")...); err != nil {
		t.Fatal(err)
	}
	runGit(t, gitBin, remoteDir, "update-ref", "-d", "refs/heads/topic")
	runRawJJ(t, jjBin, dir, "git", "fetch")

	listRes, err := runner.Read(ctx, jj.BookmarkListArgs(jj.BookmarkTemplate(ver))...)
	if err != nil {
		t.Fatalf("BookmarkListArgs failed: %v", err)
	}
	bms, err := jj.ParseBookmarks(listRes.Stdout)
	if err != nil {
		t.Fatalf("ParseBookmarks failed: %v", err)
	}
	var topicBM *jj.BookmarkRef
	for i := range bms {
		if bms[i].Name == "topic" && bms[i].Remote == "" {
			topicBM = &bms[i]
			break
		}
	}
	if topicBM == nil || !topicBM.Conflict {
		t.Fatalf("expected conflicted local topic bookmark, got %+v", bms)
	}
	hasNil := false
	hasS1 := false
	for _, tgt := range topicBM.Target {
		if tgt == nil {
			hasNil = true
		} else if *tgt == s1ID {
			hasS1 = true
		}
	}
	if !hasNil || !hasS1 {
		t.Fatalf("expected conflict Target to include nil and s1 (%s), got %+v", s1ID, topicBM.Target)
	}

	// Also create a second divergent conflict [h1, h2] without nil via pushed branch moved in bare remote.
	if _, err := runner.Write(ctx, jj.BookmarkCreateArgs(s2ID, "seed-s2")...); err != nil {
		t.Fatal(err)
	}
	runRawJJ(t, jjBin, dir, "git", "push", "--bookmark", "seed-s2")
	if _, err := runner.Write(ctx, jj.BookmarkCreateArgs(baseID, "both")...); err != nil {
		t.Fatal(err)
	}
	runRawJJ(t, jjBin, dir, "git", "push", "--bookmark", "both")
	if _, err := runner.Write(ctx, jj.BookmarkSetArgs(s1ID, "both")...); err != nil {
		t.Fatal(err)
	}
	runGit(t, gitBin, remoteDir, "update-ref", "refs/heads/both", s2ID)
	runRawJJ(t, jjBin, dir, "git", "fetch")

	listRes2, err := runner.Read(ctx, jj.BookmarkListArgs(jj.BookmarkTemplate(ver))...)
	if err != nil {
		t.Fatal(err)
	}
	bms2, err := jj.ParseBookmarks(listRes2.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	var bothBM *jj.BookmarkRef
	for i := range bms2 {
		if bms2[i].Name == "both" && bms2[i].Remote == "" {
			bothBM = &bms2[i]
			break
		}
	}
	if bothBM == nil || !bothBM.Conflict {
		t.Fatalf("expected conflicted local 'both' bookmark, got %+v", bms2)
	}

	// Drive Bookmarks tab in workspace Model UI and resolve topic via click on "Resolve topic to <s1ID[:8]>".
	ws, err := jj.ResolveWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  ws,
		Version: ver,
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
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(m.RawRows.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tt.Click("Bookmarks"); err != nil {
		t.Fatalf("Click Bookmarks: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	resolveBtn := "Resolve topic to " + s1ID[:8]
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, ok := tt.Find(resolveBtn); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tt.Click(resolveBtn); err != nil {
		t.Fatalf("Click %s: %v", resolveBtn, err)
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		resolved := false
		for _, bm := range m.BookmarksState.Bookmarks.Peek() {
			if bm.Name == "topic" && bm.Remote == "" && !bm.Conflict && len(bm.Target) == 1 && bm.Target[0] != nil && *bm.Target[0] == s1ID {
				resolved = true
				break
			}
		}
		if resolved {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Verify via fresh real jj read that topic is no longer conflicted.
	listAfter, err := runner.Read(ctx, jj.BookmarkListArgs(jj.BookmarkTemplate(ver))...)
	if err != nil {
		t.Fatal(err)
	}
	bmsAfter, err := jj.ParseBookmarks(listAfter.Stdout)
	if err != nil {
		t.Fatal(err)
	}
	for _, bm := range bmsAfter {
		if bm.Name == "topic" && bm.Remote == "" {
			if bm.Conflict {
				t.Fatalf("expected topic conflict to be resolved, still conflicted: %+v", bm)
			}
			return
		}
	}
	t.Fatalf("resolved topic bookmark not found in final list: %+v", bmsAfter)
}

func TestE2E_M2_RebaseAndSquash(t *testing.T) {
	jjBin, _ := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	dir := filepath.Join(tmpRoot, "repo")
	initColocatedJJ(t, jjBin, dir)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runner := &jj.ExecRunner{Bin: jjBin, Repo: dir}
	verOut, err := runner.Read(ctx, "--version")
	if err != nil {
		t.Fatal(err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatal(err)
	}

	// Build tree: main -> a1 -> a2, plus main -> b1.
	mustWriteFile(t, filepath.Join(dir, "m.txt"), "main\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "main")
	mainID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"main")`, "-T", "commit_id"))

	mustWriteFile(t, filepath.Join(dir, "a1.txt"), "a1\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "a1")
	mustWriteFile(t, filepath.Join(dir, "a2.txt"), "a2\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "a2")

	runRawJJ(t, jjBin, dir, "new", mainID)
	mustWriteFile(t, filepath.Join(dir, "b1.txt"), "b1\n")
	runRawJJ(t, jjBin, dir, "commit", "-m", "b1")

	a1ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a1")`, "-T", "commit_id"))
	a2ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a2")`, "-T", "commit_id"))
	b1ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"b1")`, "-T", "commit_id"))

	ws, err := jj.ResolveWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	svc := repo.NewService(repo.ServiceOptions{
		Layout:  ws,
		Version: ver,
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
	waitLogReady(t, tt, m, a1ID, a2ID, b1ID)

	// Rebase 2 revisions [a1, a2] onto b1 via DnD handler confirmation flow.
	m.SelectedSet.Clear()
	m.SelectedSet.Add(a1ID)
	m.SelectedSet.Add(a2ID)
	tt.Frame()

	dragA1, ok := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), a1ID))
	if !ok {
		t.Fatalf("Drag handle for a1 not found")
	}
	targetB1, ok := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), b1ID))
	if !ok {
		t.Fatalf("Drag handle for b1 not found")
	}
	from := dragA1.Center()
	to := ui.Point{X: targetB1.X + 120, Y: targetB1.Center().Y}

	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
	tt.MoveTo(to)
	tt.ReleaseButton(to, 0)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, ok := tt.Find("Confirm Drop"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tt.Click("Confirm Drop"); err != nil {
		t.Fatalf("Click Confirm Drop (multi-rebase): %v; texts=%v", err, tt.Texts())
	}

	// Wait until a1's parent becomes b1.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		p := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a1")`, "-T", `parents.map(|c| c.commit_id()).join(",")`))
		if p == b1ID {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a1")`, "-T", `parents.map(|c| c.commit_id()).join(",")`)); got != b1ID {
		t.Fatalf("expected a1 parent = b1 (%s), got %q", b1ID, got)
	}

	// Now squash new a2 into new a1 via Alt-drag!
	m.SelectedSet.Clear()
	tt.Frame()
	newA1ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a1")`, "-T", "commit_id"))
	newA2ID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", `description(substring:"a2")`, "-T", "commit_id"))
	waitLogReady(t, tt, m, newA1ID, newA2ID)

	dragA2, ok := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), newA2ID))
	if !ok {
		t.Fatalf("Drag handle for newA2 (%s) not found after rebase refresh; rawRows=%d", newA2ID, len(m.RawRows.Peek()))
	}
	targetA1, ok := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), newA1ID))
	if !ok {
		t.Fatalf("Drag handle for newA1 (%s) not found after rebase refresh; rawRows=%d", newA1ID, len(m.RawRows.Peek()))
	}

	tt.HoldModifiers(ui.Alt)
	from = dragA2.Center()
	to = ui.Point{X: targetA1.X + 120, Y: targetA1.Center().Y}
	tt.PressButton(from, 0, 1)
	tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
	tt.MoveTo(to)
	tt.ReleaseButton(to, 0)
	tt.HoldModifiers(0)

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if _, ok := tt.Find("Confirm Drop"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tt.Click("Confirm Drop"); err != nil {
		t.Fatalf("Click Confirm Drop (squash): %v; texts=%v", err, tt.Texts())
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		out := runRawJJ(t, jjBin, dir, "file", "list", "-r", `description(substring:"a1")`)
		if strings.Contains(out, "a1.txt") && strings.Contains(out, "a2.txt") {
			if u := tt.Untracked(); len(u) > 0 {
				t.Fatalf("untracked UI elements: %v", u)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected a1 after squash to contain both a1.txt and a2.txt; cmds=%+v", m.CmdEntries.Peek())
}

func waitLogReady(t *testing.T, tt *ui.Tester, m *workspace.Model, wantCommitIDs ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		bmDone := m.BookmarksState == nil || !m.BookmarksState.Loading.Peek()
		if !m.LoadingLog.Peek() && !m.LoadingRev.Peek() && bmDone {
			rows := m.RawRows.Peek()
			allFound := len(rows) > 0
			for _, want := range wantCommitIDs {
				found := false
				for _, r := range rows {
					if r.CommitID == want {
						found = true
						break
					}
				}
				if !found {
					allFound = false
					break
				}
			}
			if allFound {
				tt.Frame()
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for log commits %v (loading=%v revLoading=%v rows=%d)", wantCommitIDs, m.LoadingLog.Peek(), m.LoadingRev.Peek(), len(m.RawRows.Peek()))
}

func changeShortForCommit(rows []jj.LogRow, commitID string) string {
	for _, r := range rows {
		if r.CommitID == commitID {
			if s := r.ChangeShort.Prefix + r.ChangeShort.Rest; s != "" {
				return s
			}
			return r.ChangeID
		}
	}
	return commitID
}

func TestE2E_M2_StaleSecondaryWorkspaceUpdate(t *testing.T) {
	jjBin, _ := requireJJAndGit(t)
	tmpRoot := shortTempDir(t)
	setupIsolatedJJEnv(t, tmpRoot)

	dir1 := filepath.Join(tmpRoot, "primary")
	initColocatedJJ(t, jjBin, dir1)
	mustWriteFile(t, filepath.Join(dir1, "base.txt"), "base\n")
	runRawJJ(t, jjBin, dir1, "commit", "-m", "base")

	dir2 := filepath.Join(tmpRoot, "secondary")
	runRawJJ(t, jjBin, dir1, "workspace", "add", dir2, "--name", "ws2")
	mustWriteFile(t, filepath.Join(dir2, "ws2.txt"), "ws2 work\n")
	runRawJJ(t, jjBin, dir2, "status")

	// Rewrite ws2@ tree from the primary workspace so dir2 becomes stale in jj 0.48.0.
	runRawJJ(t, jjBin, dir1, "describe", "-r", "ws2@", "-m", "mutated from primary")
	runRawJJ(t, jjBin, dir1, "new", "ws2@", "-m", "tmp")
	mustWriteFile(t, filepath.Join(dir1, "ws2.txt"), "from primary\n")
	runRawJJ(t, jjBin, dir1, "squash", "--into", "ws2@", "-u")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	runner2 := &jj.ExecRunner{Bin: jjBin, Repo: dir2}
	verOut, err := runner2.Read(ctx, "--version")
	if err != nil {
		t.Fatal(err)
	}
	ver, err := jj.ParseVersion(string(verOut.Stdout))
	if err != nil {
		t.Fatal(err)
	}
	ws2, err := jj.ResolveWorkspace(dir2)
	if err != nil {
		t.Fatal(err)
	}

	prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
	var m *workspace.Model
	svc2 := repo.NewService(repo.ServiceOptions{
		Layout:  ws2,
		Version: ver,
		Runner:  runner2,
		OnStaleChanged: func(stale bool, msg string) {
			if m != nil {
				m.NotifyStale(stale, msg)
			}
		},
	})
	m = workspace.NewModel(svc2, prefs, nil)
	t.Cleanup(func() {
		m.Close()
		svc2.Close()
	})

	tt := ui.NewTester(m.View, 1280, 900)
	t.Cleanup(tt.Close)

	snapErr := svc2.SnapshotIfClean(ctx)
	if snapErr == nil {
		t.Fatalf("expected SnapshotIfClean on stale secondary workspace to fail")
	}
	if !svc2.IsStale() {
		t.Fatalf("expected svc2.IsStale() == true after SnapshotIfClean error (%v)", snapErr)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if tt.HasExactText("Update stale") && m.StaleWarning.Peek() != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tt.HasExactText("Update stale") {
		t.Fatalf("expected Update stale button in banner; texts=%v", tt.Texts())
	}

	m.Refresh()
	waitLogReady(t, tt, m)

	// Normal write must be blocked while stale without altering ws2@.
	ws2ID := strings.TrimSpace(runRawJJ(t, jjBin, dir1, "log", "--no-graph", "-r", "ws2@", "-T", "commit_id"))
	m.DescribeRevision(ws2ID, "should remain blocked")
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if len(m.Toasts.Items.Peek()) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := strings.TrimSpace(runRawJJ(t, jjBin, dir1, "log", "--no-graph", "-r", "ws2@", "-T", "description")); got != "mutated from primary" {
		t.Fatalf("expected ws2@ description to remain unchanged while stale, got %q", got)
	}

	// Click "Update stale" -> recovers secondary workspace and clears stale banner.
	if err := tt.Click("Update stale"); err != nil {
		t.Fatalf("Click Update stale: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !svc2.IsStale() && m.StaleWarning.Peek() == "" && !tt.HasExactText("Update stale") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if svc2.IsStale() || m.StaleWarning.Peek() != "" || tt.HasExactText("Update stale") {
		t.Fatalf("stale state did not clear after Update stale (isStale=%v warning=%q)", svc2.IsStale(), m.StaleWarning.Peek())
	}

	// Now a normal write succeeds cleanly.
	recoveredID := strings.TrimSpace(runRawJJ(t, jjBin, dir2, "log", "--no-graph", "-r", "@", "-T", "commit_id"))
	m.DescribeRevision(recoveredID, "recovered in ws2")
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		got := strings.TrimSpace(runRawJJ(t, jjBin, dir2, "log", "--no-graph", "-r", "@", "-T", "description"))
		if got == "recovered in ws2" {
			if u := tt.Untracked(); len(u) > 0 {
				t.Fatalf("untracked UI elements: %v", u)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("expected recovered ws2 description; cmds=%+v", m.CmdEntries.Peek())
}

func TestE2E_M2_FullWorkflowAndReviewFocus(t *testing.T) {
	jjBin, gitBin := requireJJAndGit(t)

	t.Run("scripted_workflow_and_command_log", func(t *testing.T) {
		tmpRoot := shortTempDir(t)
		setupIsolatedJJEnv(t, tmpRoot)

		dir := filepath.Join(tmpRoot, "wf-repo")
		initColocatedJJ(t, jjBin, dir)
		mustWriteFile(t, filepath.Join(dir, "seed.txt"), "seed\n")
		runRawJJ(t, jjBin, dir, "status")

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		runner := &jj.ExecRunner{Bin: jjBin, Repo: dir, GitBin: gitBin}
		verOut, err := runner.Read(ctx, "--version")
		if err != nil {
			t.Fatal(err)
		}
		ver, err := jj.ParseVersion(string(verOut.Stdout))
		if err != nil {
			t.Fatal(err)
		}
		ws, err := jj.ResolveWorkspace(dir)
		if err != nil {
			t.Fatal(err)
		}

		prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
		svc := repo.NewService(repo.ServiceOptions{
			Layout:  ws,
			Version: ver,
			Runner:  runner,
		})
		m := workspace.NewModel(svc, prefs, nil)
		t.Cleanup(func() {
			m.Close()
			svc.Close()
		})

		tt := ui.NewTester(m.View, 1280, 900)
		t.Cleanup(tt.Close)

		baseID := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", "@", "-T", "commit_id"))
		m.Refresh()
		waitLogReady(t, tt, m, baseID)

		writeCmds := func() [][]string {
			var out [][]string
			for _, e := range m.CmdEntries.Peek() {
				if e.IsWrite {
					out = append(out, stripJJGlobalFlags(e.Args))
				}
			}
			return out
		}
		countWrite := func(first string) int {
			n := 0
			for _, args := range writeCmds() {
				if len(args) > 0 && args[0] == first {
					n++
				}
			}
			return n
		}
		waitWrite := func(desc, first string, want int) {
			t.Helper()
			deadline := time.Now().Add(8 * time.Second)
			for time.Now().Before(deadline) {
				tt.Frame()
				if countWrite(first) >= want && !m.LoadingLog.Peek() && !m.LoadingRev.Peek() {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("timed out waiting for %s (%s >= %d); cmds=%v", desc, first, want, writeCmds())
		}

		wcCommitInModel := func() string {
			for _, r := range m.RawRows.Peek() {
				if r.WC {
					return r.CommitID
				}
			}
			return ""
		}

		// 1. Describe @ with multiline + literal "JJ:" line + CRLF (Review Focus #5).
		if err := tt.Focus("Revision description"); err != nil {
			t.Fatalf("Focus Revision description: %v", err)
		}
		prevBase := baseID
		m.DescribeState.DraftText.Set("feat: headline\r\nJJ: keep literal line\r\nbody line 2\r\n")
		tt.Frame()
		if err := tt.Click("Describe (⌘S)"); err != nil {
			t.Fatalf("Click Describe: %v", err)
		}
		waitWrite("describe", "describe", 1)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			curWC := wcCommitInModel()
			if curWC != "" && curWC != prevBase && !m.LoadingLog.Peek() && !m.LoadingRev.Peek() {
				baseID = curWC
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if baseID == prevBase {
			baseID = strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--ignore-working-copy", "--no-graph", "-r", `description(substring:"feat: headline")`, "-T", "commit_id"))
		}
		waitLogReady(t, tt, m, baseID)
		gotDesc := runRawJJ(t, jjBin, dir, "log", "--ignore-working-copy", "--no-graph", "-r", baseID, "-T", "description")
		if !strings.Contains(gotDesc, "JJ: keep literal line") {
			t.Fatalf("expected JJ: literal line preserved, got %q", gotDesc)
		}

		// 2. New x3 via key 'n' on Revisions list.
		pressNew := func(parentID string, n int) string {
			waitLogReady(t, tt, m, parentID)
			m.SelectedCommitID.Set(parentID)
			tt.Frame()
			if err := tt.Focus("Revisions"); err != nil {
				t.Fatalf("Focus Revisions (%d): %v", n, err)
			}
			beforeWC := wcCommitInModel()
			tt.Key(0, ui.KeyN)
			waitWrite("new", "new", n)
			var wcID string
			dl := time.Now().Add(5 * time.Second)
			for time.Now().Before(dl) {
				tt.Frame()
				curWC := wcCommitInModel()
				if curWC != "" && curWC != beforeWC && !m.LoadingLog.Peek() && !m.LoadingRev.Peek() {
					wcID = curWC
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			if wcID == "" {
				t.Fatalf("timed out waiting for new WC commit after new #%d; rows=%v", n, len(m.RawRows.Peek()))
			}
			waitLogReady(t, tt, m, wcID)
			return wcID
		}
		_ = pressNew(baseID, 1) // c1 on base
		mustWriteFile(t, filepath.Join(dir, "file1.txt"), "c1\n")
		runRawJJ(t, jjBin, dir, "status")
		c1 := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

		_ = pressNew(baseID, 2) // c2 on base
		mustWriteFile(t, filepath.Join(dir, "file2.txt"), "c2\n")
		runRawJJ(t, jjBin, dir, "status")
		c2 := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))
		m.Refresh()

		c3 := pressNew(c2, 3) // c3 on snapshotted c2
		mustWriteFile(t, filepath.Join(dir, "file3.txt"), "c3\n")
		runRawJJ(t, jjBin, dir, "status")
		c3 = strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--ignore-working-copy", "--no-graph", "-r", "@", "-T", "commit_id"))

		// 3. Drag-rebase c3 onto c1.
		m.Refresh()
		waitLogReady(t, tt, m, baseID, c1, c2, c3)
		m.SelectedSet.Clear()
		tt.Frame()

		dragC3, ok1 := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), c3))
		targetC1, ok2 := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), c1))
		if !ok1 || !ok2 {
			t.Fatalf("drag handles not found for rebase (c3=%v c1=%v)", ok1, ok2)
		}
		from := dragC3.Center()
		to := ui.Point{X: targetC1.X + 120, Y: targetC1.Center().Y}
		tt.PressButton(from, 0, 1)
		tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
		tt.MoveTo(to)
		tt.ReleaseButton(to, 0)
		waitWrite("rebase", "rebase", 1)

		// 4. Alt-drag squash c2 into c1.
		newC3 := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", "@", "-T", "commit_id"))
		m.Refresh()
		waitLogReady(t, tt, m, baseID, c1, c2, newC3)
		m.SelectedSet.Clear()
		tt.Frame()

		dragC2, ok1 := tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), c2))
		targetC1, ok2 = tt.Find("Drag " + changeShortForCommit(m.RawRows.Peek(), c1))
		if !ok1 || !ok2 {
			t.Fatalf("drag handles not found for squash (c2=%v c1=%v)", ok1, ok2)
		}
		tt.HoldModifiers(ui.Alt)
		from = dragC2.Center()
		to = ui.Point{X: targetC1.X + 120, Y: targetC1.Center().Y}
		tt.PressButton(from, 0, 1)
		tt.MoveTo(ui.Point{X: from.X + 16, Y: from.Y + 4})
		tt.MoveTo(to)
		tt.ReleaseButton(to, 0)
		tt.HoldModifiers(0)
		waitUIE2E(t, tt, "squash confirmation dialog", func() bool {
			return tt.HasExactText("Confirm Drop")
		})
		if err := tt.Click("Confirm Drop"); err != nil {
			t.Fatalf("Click Confirm Drop: %v", err)
		}
		waitWrite("squash", "squash", 1)

		// 5. Bookmark create at baseID, then move to newC1 (@-).
		newC1 := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", "@-", "-T", "commit_id"))
		m.Refresh()
		waitLogReady(t, tt, m, baseID, newC1)
		m.SelectedCommitID.Set(baseID)
		tt.Frame()
		if err := tt.Click("Bookmarks"); err != nil {
			t.Fatalf("Click Bookmarks: %v", err)
		}
		if err := tt.Focus("New bookmark name"); err != nil {
			t.Fatalf("Focus New bookmark name: %v", err)
		}
		tt.Type("topic")
		if err := tt.Click("Create Bookmark"); err != nil {
			t.Fatalf("Click Create Bookmark: %v", err)
		}
		waitWrite("bookmark create", "bookmark", 1)

		m.SelectedCommitID.Set(newC1)
		tt.Frame()
		waitUIE2E(t, tt, "Move topic visible", func() bool {
			return tt.HasExactText("Move topic")
		})
		if err := tt.Click("Move topic"); err != nil {
			t.Fatalf("Click Move topic: %v", err)
		}
		if err := tt.Click("Confirm Move"); err != nil {
			t.Fatalf("Click Confirm Move: %v", err)
		}
		waitWrite("bookmark move", "bookmark", 2)

		// 6. Create identical-tree divergence (Review Focus #4) and converge via Divergence modal.
		if err := tt.Click("Log"); err != nil {
			t.Fatalf("Click Log: %v", err)
		}
		divChg := strings.TrimSpace(runRawJJ(t, jjBin, dir, "log", "--no-graph", "-r", "@", "-T", "change_id"))
		divOp := strings.TrimSpace(runRawJJ(t, jjBin, dir, "op", "log", "--no-graph", "-n", "1", "-T", "id"))
		runRawJJ(t, jjBin, dir, "describe", "-r", "@", "-m", "div-copy-1")
		runRawJJ(t, jjBin, dir, "--at-op", divOp, "describe", "-r", "@", "-m", "div-copy-2")
		runRawJJ(t, jjBin, dir, "status")

		m.Refresh()
		waitLogReady(t, tt, m)
		waitUIE2E(t, tt, "divergent pill visible", func() bool {
			return tt.HasExactText("divergent")
		})
		if err := tt.Click("divergent"); err != nil {
			t.Fatalf("Click divergent pill: %v", err)
		}
		waitUIE2E(t, tt, "identical-tree interdiff and Converge button", func() bool {
			if !tt.HasExactText("Converge") || m.DivergenceState.Loading.Peek() || m.DivergenceState.LoadingDiff.Peek() {
				return false
			}
			files := m.DivergenceState.InterdiffFiles.Peek()
			return len(files) == 0 || (len(files) == 1 && files[0].DisplayPath() == "JJ-COMMIT-DESCRIPTION")
		})
		if err := tt.Click("Converge"); err != nil {
			t.Fatalf("Click Converge: %v", err)
		}
		waitWrite("converge", "converge", 1)

		// 7. Undo x2 -> Redo.
		if err := tt.Click("Undo"); err != nil {
			t.Fatalf("Click Undo 1: %v", err)
		}
		waitWrite("undo 1", "undo", 1)
		if err := tt.Click("Undo"); err != nil {
			t.Fatalf("Click Undo 2: %v", err)
		}
		waitWrite("undo 2", "undo", 2)
		if err := tt.Click("Redo"); err != nil {
			t.Fatalf("Click Redo: %v", err)
		}
		waitWrite("redo", "redo", 1)

		// Assert Command Log contains the literal write argvs in exact order.
		gotWrites := writeCmds()
		wantSeq := [][]string{
			{"describe", "-r"},
			{"new"},
			{"new"},
			{"new"},
			{"rebase", "-r", c3, "-o", c1},
			{"squash", "-f", c2, "-t", c1, "-u"},
			{"bookmark", "create", "-r", baseID, "--", "topic"},
			{"bookmark", "move", "-t", newC1, "--", "topic"},
			{"converge", "-r", "change_id(" + divChg + ")", "--no-interactive"},
			{"undo"},
			{"undo"},
			{"redo"},
		}
		if len(gotWrites) != len(wantSeq) {
			t.Fatalf("write commands count = %d, want %d\ngot:  %v\nwant: %v", len(gotWrites), len(wantSeq), gotWrites, wantSeq)
		}
		for i, want := range wantSeq {
			if i == 0 {
				if len(gotWrites[i]) < 4 || gotWrites[i][0] != "describe" || gotWrites[i][len(gotWrites[i])-1] != "--stdin" {
					t.Fatalf("cmd[0] = %v, want describe -r ... --stdin", gotWrites[i])
				}
				continue
			}
			if want[0] == "new" {
				if len(gotWrites[i]) < 1 || gotWrites[i][0] != "new" {
					t.Fatalf("cmd[%d] = %v, want new ...", i, gotWrites[i])
				}
				continue
			}
			if !slices.Equal(gotWrites[i], want) {
				t.Fatalf("cmd[%d] = %v, want %v", i, gotWrites[i], want)
			}
		}
		if u := tt.Untracked(); len(u) > 0 {
			t.Fatalf("untracked UI elements: %v", u)
		}
	})

	t.Run("review_focus_1_empty_repo", func(t *testing.T) {
		tmpRoot := shortTempDir(t)
		setupIsolatedJJEnv(t, tmpRoot)
		emptyDir := filepath.Join(tmpRoot, "empty")
		initColocatedJJ(t, jjBin, emptyDir)

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		runner := &jj.ExecRunner{Bin: jjBin, Repo: emptyDir}
		verOut, err := runner.Read(ctx, "--version")
		if err != nil {
			t.Fatal(err)
		}
		ver, err := jj.ParseVersion(string(verOut.Stdout))
		if err != nil {
			t.Fatal(err)
		}
		ws, err := jj.ResolveWorkspace(emptyDir)
		if err != nil {
			t.Fatal(err)
		}
		prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
		svc := repo.NewService(repo.ServiceOptions{Layout: ws, Version: ver, Runner: runner})
		m := workspace.NewModel(svc, prefs, nil)
		t.Cleanup(func() {
			m.Close()
			svc.Close()
		})
		tt := ui.NewTester(m.View, 1100, 700)
		t.Cleanup(tt.Close)

		m.Refresh()
		waitLogReady(t, tt, m)
		if !tt.HasExactText("root") || !tt.HasExactText("@") {
			t.Fatalf("expected root and @ in empty repo, texts=%v", tt.Texts())
		}
		if tt.HasExactText("Drag zzzzzzzz") {
			t.Fatalf("root row must not display a drag handle")
		}
		if err := tt.RightClick("root"); err != nil {
			t.Fatalf("right-click root: %v", err)
		}
		if err := tt.ChooseMenuItem("Abandon"); err == nil {
			t.Fatalf("expected Abandon on root to be disabled")
		}
		if u := tt.Untracked(); len(u) > 0 {
			t.Fatalf("untracked UI elements: %v", u)
		}
	})

	t.Run("review_focus_7_external_git_commit", func(t *testing.T) {
		tmpRoot := shortTempDir(t)
		setupIsolatedJJEnv(t, tmpRoot)
		gitDir := filepath.Join(tmpRoot, "colocated")
		initColocatedJJ(t, jjBin, gitDir)
		mustWriteFile(t, filepath.Join(gitDir, "init.txt"), "init\n")
		runRawJJ(t, jjBin, gitDir, "commit", "-m", "initial jj")

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		runner := &jj.ExecRunner{Bin: jjBin, Repo: gitDir, GitBin: gitBin}
		verOut, err := runner.Read(ctx, "--version")
		if err != nil {
			t.Fatal(err)
		}
		ver, err := jj.ParseVersion(string(verOut.Stdout))
		if err != nil {
			t.Fatal(err)
		}
		ws, err := jj.ResolveWorkspace(gitDir)
		if err != nil {
			t.Fatal(err)
		}
		prefs := app.NewAppPrefs(app.NewMemoryPrefsStore())
		var m *workspace.Model
		svc := repo.NewService(repo.ServiceOptions{
			Layout:           ws,
			Version:          ver,
			Runner:           runner,
			SnapshotDebounce: 10 * time.Millisecond,
			OnRepoChanged: func(repo.ChangeKind) {
				if m != nil {
					m.NotifyRepoChanged()
				}
			},
		})
		m = workspace.NewModel(svc, prefs, nil)
		if err := svc.StartWatching(); err != nil {
			t.Fatalf("StartWatching: %v", err)
		}
		t.Cleanup(func() {
			m.Close()
			svc.Close()
		})

		tt := ui.NewTester(m.View, 1100, 700)
		t.Cleanup(tt.Close)

		m.Refresh()
		waitLogReady(t, tt, m)

		// Perform an external `git commit` outside jj-cliente.
		mustWriteFile(t, filepath.Join(gitDir, "ext.txt"), "external\n")
		runGit(t, gitBin, gitDir, "add", "ext.txt")
		runGit(t, gitBin, gitDir, "commit", "-m", "external git commit")

		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if tt.HasText("external git commit") {
				if u := tt.Untracked(); len(u) > 0 {
					t.Fatalf("untracked UI elements: %v", u)
				}
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("expected colocated watcher/import to surface external git commit; texts=%v", tt.Texts())
	})
}

func waitUIE2E(t *testing.T, tt *ui.Tester, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
}

func stripJJGlobalFlags(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		if a == "--no-pager" || strings.HasPrefix(a, "--color=") {
			i++
			continue
		}
		if (a == "-R" || a == "--config" || a == "--at-op") && i+1 < len(args) {
			i += 2
			continue
		}
		if strings.HasPrefix(a, "--config=") || strings.HasPrefix(a, "--at-op=") {
			i++
			continue
		}
		break
	}
	return slices.Clone(args[i:])
}

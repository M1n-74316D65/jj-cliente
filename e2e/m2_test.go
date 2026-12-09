package e2e_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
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

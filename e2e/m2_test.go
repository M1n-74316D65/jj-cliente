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

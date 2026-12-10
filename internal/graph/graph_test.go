package graph_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParse_UnitTopologies(t *testing.T) {
	t.Run("linear_and_root_termination", func(t *testing.T) {
		rows := []jj.LogRow{
			{
				Graph:      "@  ",
				CommitNode: jj.CommitNode{CommitID: "aaa", WC: true},
			},
			{
				Graph:      "○  ",
				CommitNode: jj.CommitNode{CommitID: "bbb"},
			},
			{
				Graph:      "◆  ",
				CommitNode: jj.CommitNode{CommitID: jj.RootCommitID, Root: true, Immutable: true},
			},
		}

		lay := graph.Parse(rows)
		if lay.MaxLanes != 1 || len(lay.Rows) != 3 {
			t.Fatalf("unexpected layout header: MaxLanes=%d len=%d", lay.MaxLanes, len(lay.Rows))
		}
		if lay.Rows[0].NodeKind != graph.NodeWorkingCopy || len(lay.Rows[0].TopLanes) != 0 {
			t.Fatalf("row 0 unexpected: %+v", lay.Rows[0])
		}
		if !reflect.DeepEqual(lay.Rows[0].Steps, [][]graph.Edge{{{FromLane: 0, ToLane: 0, Kind: graph.EdgeSolid}}}) {
			t.Fatalf("row 0 steps = %#v", lay.Rows[0].Steps)
		}
		if !reflect.DeepEqual(lay.Rows[1].TopLanes, []int{0}) || lay.Rows[1].NodeKind != graph.NodeNormal {
			t.Fatalf("row 1 unexpected: %+v", lay.Rows[1])
		}
		if lay.Rows[2].NodeKind != graph.NodeRoot || len(lay.Rows[2].Steps) != 0 {
			t.Fatalf("root row 2 should terminate lane: %+v", lay.Rows[2])
		}
	})

	t.Run("fork_merge_overpass_octopus_and_left_merge", func(t *testing.T) {
		rows := []jj.LogRow{
			{
				Graph:      "@    ",
				Below:      []string{"├─╮"},
				CommitNode: jj.CommitNode{CommitID: "m2", WC: true},
			},
			{
				Graph:      "│ ○  ",
				Below:      nil,
				CommitNode: jj.CommitNode{CommitID: "b2"},
			},
			{
				Graph:      "│ │ ○  ",
				Below:      []string{"├─│─╯"},
				CommitNode: jj.CommitNode{CommitID: "tip"},
			},
			{
				Graph:      "○ │      ",
				Below:      []string{"├─│─┬─╮"},
				CommitNode: jj.CommitNode{CommitID: "octo"},
			},
			{
				Graph:      "│ │ │ ○  ",
				Below:      []string{"│ ├─│─╯"},
				CommitNode: jj.CommitNode{CommitID: "sideC"},
			},
			{
				Graph:      "│ ×  ",
				Below:      []string{"╭─┤"},
				CommitNode: jj.CommitNode{CommitID: "cmerge", Conflict: true, ParentsConflict: false},
			},
			{
				Graph:      "○ │  ",
				CommitNode: jj.CommitNode{CommitID: "sideB"},
			},
		}

		lay := graph.Parse(rows)
		if lay.MaxLanes != 4 {
			t.Fatalf("MaxLanes = %d, want 4", lay.MaxLanes)
		}

		// Row 0: fork ├─╮ -> 0->0, 0->1
		wantFork := [][]graph.Edge{{{FromLane: 0, ToLane: 0}, {FromLane: 0, ToLane: 1}}}
		if !reflect.DeepEqual(lay.Rows[0].Steps, wantFork) {
			t.Fatalf("fork steps = %#v, want %#v", lay.Rows[0].Steps, wantFork)
		}

		// Row 2: overpass ├─│─╯ -> 0->0, 1->1 (overpass), 2->0 (merge)
		wantOverpass := [][]graph.Edge{{{FromLane: 0, ToLane: 0}, {FromLane: 1, ToLane: 1}, {FromLane: 2, ToLane: 0}}}
		if !reflect.DeepEqual(lay.Rows[2].Steps, wantOverpass) {
			t.Fatalf("overpass steps = %#v, want %#v", lay.Rows[2].Steps, wantOverpass)
		}

		// Row 3: octopus ├─│─┬─╮ -> 0->0, 0->2, 0->3 plus overpass 1->1
		wantOcto := [][]graph.Edge{{{FromLane: 0, ToLane: 0}, {FromLane: 0, ToLane: 2}, {FromLane: 0, ToLane: 3}, {FromLane: 1, ToLane: 1}}}
		if !reflect.DeepEqual(lay.Rows[3].Steps, wantOcto) {
			t.Fatalf("octo steps = %#v, want %#v", lay.Rows[3].Steps, wantOcto)
		}

		// Row 4: │ ├─│─╯ -> 0->0, 1->1, 2->2 (overpass), 3->1
		wantRow4 := [][]graph.Edge{{{FromLane: 0, ToLane: 0}, {FromLane: 1, ToLane: 1}, {FromLane: 2, ToLane: 2}, {FromLane: 3, ToLane: 1}}}
		if !reflect.DeepEqual(lay.Rows[4].Steps, wantRow4) {
			t.Fatalf("row4 steps = %#v, want %#v", lay.Rows[4].Steps, wantRow4)
		}

		// Row 5: conflict origin & left-merge ╭─┤ with active incoming lane 0 -> 0->0, 1->0, 1->1
		if lay.Rows[5].NodeLane != 1 || lay.Rows[5].NodeKind != graph.NodeConflictOrigin {
			t.Fatalf("row 5 unexpected node: %+v", lay.Rows[5])
		}
		wantLeftMerge := [][]graph.Edge{{{FromLane: 0, ToLane: 0}, {FromLane: 1, ToLane: 0}, {FromLane: 1, ToLane: 1}}}
		if !reflect.DeepEqual(lay.Rows[5].Steps, wantLeftMerge) {
			t.Fatalf("left-merge steps = %#v, want %#v", lay.Rows[5].Steps, wantLeftMerge)
		}
		if !reflect.DeepEqual(lay.Rows[6].TopLanes, []int{0, 1}) {
			t.Fatalf("row 6 TopLanes = %v, want [0 1]", lay.Rows[6].TopLanes)
		}
	})

	t.Run("elided_revisions_partial_stubs_and_multi_step_below", func(t *testing.T) {
		rows := []jj.LogRow{
			{
				Graph:      "@  ",
				Below:      []string{"~  (elided revisions)"},
				CommitNode: jj.CommitNode{CommitID: "tipB", WC: true},
			},
			{
				Graph:      "│ ○  ",
				Below:      []string{"│ ~  (elided revisions)", "├─╯"},
				CommitNode: jj.CommitNode{CommitID: "tipA"},
			},
			{
				Graph:      "◆  ",
				Below:      []string{"│", "~", ""},
				CommitNode: jj.CommitNode{CommitID: "mid"},
			},
			{
				Graph:      "○  ",
				CommitNode: jj.CommitNode{CommitID: "disjoint"},
			},
		}

		lay := graph.Parse(rows)
		want0 := [][]graph.Edge{{{FromLane: 0, ToLane: 0, Kind: graph.EdgeElided}}}
		if !reflect.DeepEqual(lay.Rows[0].Steps, want0) {
			t.Fatalf("elided row 0 steps = %#v, want %#v", lay.Rows[0].Steps, want0)
		}

		want1 := [][]graph.Edge{
			{{FromLane: 0, ToLane: 0, Kind: graph.EdgeSolid}, {FromLane: 1, ToLane: 1, Kind: graph.EdgeElided}},
			{{FromLane: 0, ToLane: 0, Kind: graph.EdgeSolid}, {FromLane: 1, ToLane: 0, Kind: graph.EdgeSolid}},
		}
		if !reflect.DeepEqual(lay.Rows[1].Steps, want1) {
			t.Fatalf("multi-step row 1 steps = %#v, want %#v", lay.Rows[1].Steps, want1)
		}
		if !reflect.DeepEqual(lay.Rows[2].TopLanes, []int{0}) {
			t.Fatalf("row 2 TopLanes = %v, want [0]", lay.Rows[2].TopLanes)
		}
		want2 := [][]graph.Edge{
			{{FromLane: 0, ToLane: 0, Kind: graph.EdgeSolid}},
			{{FromLane: 0, ToLane: 0, Kind: graph.EdgeElidedStub}},
		}
		if !reflect.DeepEqual(lay.Rows[2].Steps, want2) {
			t.Fatalf("partial stub row 2 steps = %#v, want %#v", lay.Rows[2].Steps, want2)
		}
		// Blank spacer line cleared incoming active lanes for disjoint next component.
		if len(lay.Rows[3].TopLanes) != 0 {
			t.Fatalf("expected disjoint row 3 TopLanes empty, got %v", lay.Rows[3].TopLanes)
		}
	})

	t.Run("no_graph_and_conflict_node_kinds", func(t *testing.T) {
		rows := []jj.LogRow{
			{Graph: "", CommitNode: jj.CommitNode{CommitID: "a", Conflict: true, ParentsConflict: false}},
			{Graph: "", CommitNode: jj.CommitNode{CommitID: "b", Conflict: true, ParentsConflict: true}},
			{Graph: "", CommitNode: jj.CommitNode{CommitID: "c", Hidden: true}},
			{Graph: "", CommitNode: jj.CommitNode{CommitID: "d", Immutable: true}},
		}
		lay := graph.Parse(rows)
		if lay.Rows[0].NodeKind != graph.NodeConflictOrigin ||
			lay.Rows[1].NodeKind != graph.NodeConflictInherited ||
			lay.Rows[2].NodeKind != graph.NodeHidden ||
			lay.Rows[3].NodeKind != graph.NodeImmutable {
			t.Fatalf("unexpected NodeKinds: %+v", lay.Rows)
		}
	})
}

func TestParse_RealJJCurvedTopologyParity(t *testing.T) {
	jjBin, err := exec.LookPath("jj")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("jj binary required on PATH in CI: %v", err)
		}
		t.Skipf("jj binary not found on PATH: %v", err)
	}
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("git binary required on PATH in CI: %v", err)
		}
		t.Skipf("git binary not found on PATH: %v", err)
	}

	ver, err := jj.CheckBinaryVersion(t.Context(), jjBin)
	if err != nil {
		t.Fatalf("CheckBinaryVersion failed: %v", err)
	}

	tmp, err := os.MkdirTemp("", "jjg*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tmp) })

	homeDir := filepath.Join(tmp, "home")
	xdgDir := filepath.Join(tmp, "xdg")
	cfgFile := filepath.Join(tmp, "jj.toml")
	repoDir := filepath.Join(tmp, "repo")
	for _, dir := range []string{homeDir, xdgDir, repoDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(cfgFile, []byte("user.name = \"Alice\"\nuser.email = \"alice@example.com\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("JJ_CONFIG", cfgFile)

	if out, err := exec.CommandContext(t.Context(), jjBin, "git", "init", repoDir).CombinedOutput(); err != nil {
		t.Fatalf("jj git init failed: %v\n%s", err, out)
	}

	r := &jj.ExecRunner{Bin: jjBin, Repo: repoDir, GitBin: gitBin}
	mustWrite := func(args ...string) {
		t.Helper()
		if _, err := r.Write(t.Context(), args...); err != nil {
			t.Fatalf("jj %v failed: %v", args, err)
		}
	}
	mustCommitID := func() string {
		t.Helper()
		res, err := r.Read(t.Context(), "log", "--no-graph", "-r", "@", "-T", "commit_id")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(res.Stdout))
	}

	// Build complex octopus + conflict + fork + branch graph.
	mustWrite("new", "root()", "-m", "base")
	if err := os.WriteFile(filepath.Join(repoDir, "f.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustWrite("status")
	baseID := mustCommitID()

	mustWrite("new", baseID, "-m", "side A")
	if err := os.WriteFile(filepath.Join(repoDir, "f.txt"), []byte("A\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustWrite("status")
	aID := mustCommitID()

	mustWrite("new", baseID, "-m", "side B")
	if err := os.WriteFile(filepath.Join(repoDir, "f.txt"), []byte("B\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustWrite("status")
	bID := mustCommitID()

	mustWrite("new", baseID, "-m", "side C")
	cID := mustCommitID()

	mustWrite("new", aID, bID, cID, "-m", "octopus conflict")
	octoID := mustCommitID()

	mustWrite("new", octoID, "-m", "inherited child")
	childID := mustCommitID()

	mustWrite("new", baseID, "-m", "branch2")
	br2ID := mustCommitID()

	mustWrite("new", childID, br2ID, "-m", "top merge")

	tpl := jj.ListTemplate(ver)
	for _, tc := range []struct {
		name      string
		revset    string
		wantExact map[string]graph.NodeKind
	}{
		{
			name:   "all",
			revset: "all()",
			wantExact: map[string]graph.NodeKind{
				octoID:          graph.NodeConflictOrigin,
				childID:         graph.NodeConflictInherited,
				jj.RootCommitID: graph.NodeRoot,
			},
		},
		{
			name:   "elided_at_or_root",
			revset: "@ | root()",
			wantExact: map[string]graph.NodeKind{
				jj.RootCommitID: graph.NodeRoot,
			},
		},
		{
			name:   "elided_branches_and_partial_stubs",
			revset: aID + " | " + bID + " | " + childID + " | root()",
			wantExact: map[string]graph.NodeKind{
				childID:         graph.NodeConflictInherited,
				jj.RootCommitID: graph.NodeRoot,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := r.Read(t.Context(), jj.LogArgs(tc.revset, 0, tpl)...)
			if err != nil {
				t.Fatalf("jj log -r %s failed: %v", tc.revset, err)
			}
			rows, err := jj.ParseLog(res.Stdout)
			if err != nil {
				t.Fatalf("ParseLog failed: %v", err)
			}
			lay := graph.Parse(rows)
			if len(lay.Rows) != len(rows) || lay.MaxLanes < 1 {
				t.Fatalf("unexpected layout: rows=%d lay=%d MaxLanes=%d", len(rows), len(lay.Rows), lay.MaxLanes)
			}

			byCommit := make(map[string]graph.RowLayout, len(rows))
			for idx, row := range rows {
				rl := lay.Rows[idx]
				byCommit[row.CommitID] = rl
				if idx > 0 {
					// If previous row had outgoing edges (without blank spacer), next row's TopLanes must contain NodeLane
					// unless a new disconnected root began cleanly.
					hasEdgeToNode := false
					for _, l := range rl.TopLanes {
						if l == rl.NodeLane {
							hasEdgeToNode = true
							break
						}
					}
					if len(rl.TopLanes) > 0 && !hasEdgeToNode {
						t.Fatalf("row %d (%s) NodeLane=%d missing from TopLanes=%v\nprevBelow=%q\ncurGraph=%q",
							idx, row.Subject, rl.NodeLane, rl.TopLanes, rows[idx-1].Below, row.Graph)
					}
				}
			}

			for cid, wantKind := range tc.wantExact {
				rl, ok := byCommit[cid]
				if !ok {
					t.Fatalf("commit %s missing from rows", cid)
				}
				if rl.NodeKind != wantKind {
					t.Fatalf("commit %s NodeKind = %v, want %v", cid, rl.NodeKind, wantKind)
				}
			}
		})
	}
}

func TestIncrementalParser_ParityWithBatchParse(t *testing.T) {
	rows := []jj.LogRow{
		{Graph: "@ │ ", CommitNode: jj.CommitNode{CommitID: "c1", WC: true}},
		{Graph: "○ │ ", Below: []string{"├─╮ "}, CommitNode: jj.CommitNode{CommitID: "c2"}},
		{Graph: "│ ○ ", Below: []string{"├─╯ "}, CommitNode: jj.CommitNode{CommitID: "c3"}},
		{Graph: "○ │ ", Below: []string{"~ │   (elided revisions)", "│ ~  "}, CommitNode: jj.CommitNode{CommitID: "c4"}},
		{Graph: "◆   ", Below: []string{""}, CommitNode: jj.CommitNode{CommitID: jj.RootCommitID, Root: true, Immutable: true}},
		{Graph: "○   ", CommitNode: jj.CommitNode{CommitID: "c5"}},
		{Graph: "", CommitNode: jj.CommitNode{CommitID: "c6"}},
	}

	if gotEmpty := graph.NewIncrementalParser().Finish(nil); len(gotEmpty.Rows) != 0 || gotEmpty.MaxLanes != 0 {
		t.Fatalf("expected empty Finish(nil), got %+v", gotEmpty)
	}

	// Stream through rows flushing intermediate snapshots with both pending and partial Below states.
	p := graph.NewIncrementalParser()
	for i := 0; i < len(rows); i++ {
		snap := p.SnapshotWithPending(&rows[i])
		wantPrefix := graph.Parse(rows[:i+1])
		if !reflect.DeepEqual(snap, wantPrefix) {
			t.Fatalf("snapshot mismatch at row %d:\ngot:  %#v\nwant: %#v", i, snap, wantPrefix)
		}
		if i < len(rows)-1 {
			p.CommitRow(rows[i])
		}
	}
	final := p.Finish(&rows[len(rows)-1])
	wantAll := graph.Parse(rows)
	if !reflect.DeepEqual(final, wantAll) {
		t.Fatalf("final Finish layout mismatch:\ngot:  %#v\nwant: %#v", final, wantAll)
	}
}

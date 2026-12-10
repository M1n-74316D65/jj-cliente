//go:build bench

package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/M1n-74316D65/jj-cliente/internal/graph"
	"github.com/M1n-74316D65/jj-cliente/internal/jj"
	logview "github.com/M1n-74316D65/jj-cliente/internal/views/log"
)

var (
	benchOnce     sync.Once
	rawLog5k      []byte
	rawLog50k     []byte
	rows5k        []jj.LogRow
	rows50k       []jj.LogRow
	layout50k     graph.Layout
	items50kCache []logview.LogItem
)

func initBenchFixtures() {
	benchOnce.Do(func() {
		rawLog5k = generateSyntheticGraphedLog(5000)
		rawLog50k = generateSyntheticGraphedLog(50000)

		var err error
		rows5k, err = jj.ParseLog(rawLog5k)
		if err != nil {
			panic(fmt.Sprintf("parse 5k bench fixture: %v", err))
		}
		rows50k, err = jj.ParseLog(rawLog50k)
		if err != nil {
			panic(fmt.Sprintf("parse 50k bench fixture: %v", err))
		}
		layout50k = graph.Parse(rows50k)
		items50kCache = logview.BuildItems(rows50k, layout50k, true, false)
	})
}

func generateSyntheticGraphedLog(n int) []byte {
	var buf bytes.Buffer
	buf.Grow(n * 420)

	for i := 0; i < n; i++ {
		prefix := "○ │ "
		switch {
		case i == 0:
			prefix = "@ │ "
		case i == n-1:
			prefix = "◆   "
		case i%11 == 3:
			prefix = "│ ○ "
		case i%11 == 7:
			prefix = "○ │ │ "
		}

		parentIdx := i + 1
		if parentIdx >= n {
			parentIdx = n - 1
		}
		parents := []string{fmt.Sprintf("%040x", parentIdx)}
		if i%11 == 3 && i+2 < n {
			parents = append(parents, fmt.Sprintf("%040x", i+2))
		}
		if i == n-1 {
			parents = nil
		}

		cid := fmt.Sprintf("%040x", i)
		if i == n-1 {
			cid = jj.RootCommitID
		}
		chid := fmt.Sprintf("%040x", 0x90000000+i)
		node := jj.CommitNode{
			CommitID: cid,
			ChangeID: chid,
			Parents:  parents,
			Subject:  fmt.Sprintf("perf: synthetic commit %d in multi-lane graph stream", i),
			Author: jj.Signature{
				Name:      "Benchmark Bot",
				Email:     "bench@example.com",
				Timestamp: "2026-12-09T12:00:00Z",
			},
			ChangeShort: jj.Shortest{
				Prefix: chid[32:36],
				Rest:   chid[36:40],
			},
			CommitShort: jj.Shortest{
				Prefix: cid[32:36],
				Rest:   cid[36:40],
			},
			WC:        i == 0,
			Immutable: i == n-1,
			Root:      i == n-1,
			Conflict:  i%97 == 1,
		}
		if i == 0 {
			node.LocalBookmarks = []jj.BookmarkRef{{Name: "main", Present: true}}
			node.Tags = []jj.TagRef{{Name: "v0.1.0"}}
		} else if i%250 == 0 {
			node.LocalBookmarks = []jj.BookmarkRef{{Name: fmt.Sprintf("topic-%d", i), Present: true}}
		}

		enc, _ := json.Marshal(node)
		buf.WriteString(prefix)
		buf.WriteByte(0x1f)
		buf.Write(enc)
		buf.WriteByte('\n')

		// Add realistic connector / elided continuation lines roughly every 7th commit.
		switch i % 11 {
		case 2:
			buf.WriteString("├─╮ \n")
		case 3:
			buf.WriteString("├─╯ \n")
		case 6:
			buf.WriteString("~ │   (elided revisions)\n")
		case 7:
			buf.WriteString("│ ├─╯ \n")
		}
	}
	return buf.Bytes()
}

func scanStreamLines(data []byte) ([]jj.LogRow, error) {
	rows := make([]jj.LogRow, 0, bytes.Count(data, []byte("\n"))+1)
	rest := data
	for len(rest) > 0 {
		nl := bytes.IndexByte(rest, '\n')
		var line []byte
		if nl >= 0 {
			line = rest[:nl]
			rest = rest[nl+1:]
		} else {
			line = rest
			rest = nil
		}
		if len(bytes.TrimSpace(line)) == 0 {
			if len(rows) > 0 {
				rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, "")
			}
			continue
		}
		if bytes.IndexByte(line, 0x1f) >= 0 || bytes.HasPrefix(bytes.TrimSpace(line), []byte("{")) {
			rows = append(rows, jj.LogRow{})
			if err := jj.ParseLogLineInto(line, &rows[len(rows)-1]); err != nil {
				return nil, err
			}
			continue
		}
		if len(rows) > 0 {
			rows[len(rows)-1].Below = append(rows[len(rows)-1].Below, string(line))
		}
	}
	return rows, nil
}

func BenchmarkStreamParse5k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := scanStreamLines(rawLog5k)
		if err != nil || len(rows) != 5000 {
			b.Fatalf("scanStreamLines failed: rows=%d err=%v", len(rows), err)
		}
	}
}

func BenchmarkBatchParse5k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, err := jj.ParseLog(rawLog5k)
		if err != nil || len(rows) != 5000 {
			b.Fatalf("ParseLog failed: rows=%d err=%v", len(rows), err)
		}
	}
}

func BenchmarkGraphLayout5k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lay := graph.Parse(rows5k)
		if len(lay.Rows) != 5000 {
			b.Fatalf("layout rows=%d, want 5000", len(lay.Rows))
		}
	}
}

func BenchmarkIncrementalGraph5k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := graph.NewIncrementalParser()
		for idx := range rows5k {
			p.CommitRow(rows5k[idx])
			if (idx+1)%500 == 0 {
				_ = p.SnapshotWithPending(nil)
			}
		}
		lay := p.Finish(nil)
		if len(lay.Rows) != 5000 {
			b.Fatalf("incremental layout rows=%d, want 5000", len(lay.Rows))
		}
	}
}

func BenchmarkGraphLayout50k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lay := graph.Parse(rows50k)
		if len(lay.Rows) != 50000 {
			b.Fatalf("layout rows=%d, want 50000", len(lay.Rows))
		}
	}
}

func BenchmarkBuildItems50k(b *testing.B) {
	initBenchFixtures()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		items := logview.BuildItems(rows50k, layout50k, true, false)
		if len(items) != 50000 {
			b.Fatalf("items=%d, want 50000", len(items))
		}
	}
}

func TestBench_LogScrollMemory50k(t *testing.T) {
	initBenchFixtures()

	runtime.GC()
	var msBefore runtime.MemStats
	runtime.ReadMemStats(&msBefore)

	st := &logview.State{
		Items:            ui.NewSignalFunc(items50kCache, nil),
		SelectedCommitID: ui.NewSignal(items50kCache[0].Key()),
		SelectedSet:      ui.NewSet[string](),
		RevsetDraft:      ui.NewSignal("all()"),
		ActiveRevset:     ui.NewSignal("all()"),
		RevsetError:      ui.NewSignal(""),
		Loading:          ui.NewSignal(false),
	}

	tt := ui.NewTester(func() { logview.View(st) }, 920, 720)
	t.Cleanup(tt.Close)

	deadline := time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if tt.HasText("synthetic commit 0") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out rendering first 50k virtualized list rows; texts=%v", tt.Texts())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads after initial 50k render: %v", u)
	}

	// Scroll progressively across top/middle/deep rows to verify virtualization and O(viewport) heap.
	for i := 0; i < 25; i++ {
		tt.Wheel(ui.Point{X: 400, Y: 400}, 0, -2400, false, 0)
		tt.Frame()
	}
	// Verify virtualized list didn't materialize anywhere near 50k rows in text elements.
	if renderedTexts := tt.Texts(); len(renderedTexts) > 600 {
		t.Fatalf("expected virtualized viewport elements, got %d rendered strings", len(renderedTexts))
	}
	// Jump selection to the bottom-most commit and verify scrolling back up works smoothly.
	st.SelectedCommitID.Set(items50kCache[len(items50kCache)-1].Key())
	tt.Frame()
	for i := 0; i < 10; i++ {
		tt.Wheel(ui.Point{X: 400, Y: 400}, 0, 2400, false, 0)
		tt.Frame()
	}

	for _, u := range tt.Untracked() {
		if strings.Contains(u, "jj-cliente/") {
			t.Fatalf("unexpected untracked signal read during 50k scroll: %s", u)
		}
	}

	runtime.GC()
	var msAfter runtime.MemStats
	runtime.ReadMemStats(&msAfter)

	var retainedMiB float64
	if msAfter.HeapAlloc > msBefore.HeapAlloc {
		retainedMiB = float64(msAfter.HeapAlloc-msBefore.HeapAlloc) / (1024 * 1024)
	}
	t.Logf("50k LogView retained HeapAlloc delta: %.2f MiB (before=%d MiB, after=%d MiB)",
		retainedMiB, msBefore.HeapAlloc/(1024*1024), msAfter.HeapAlloc/(1024*1024))

	const maxRetainedMiB = 128.0
	if retainedMiB > maxRetainedMiB {
		t.Fatalf("50k scroll retained heap %.2f MiB exceeds %.0f MiB budget", retainedMiB, maxRetainedMiB)
	}
}

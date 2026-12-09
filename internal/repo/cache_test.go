package repo_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/M1n-74316D65/jj-cliente/internal/repo"
)

func TestLRUCache_EvictionAndKeyIsolation(t *testing.T) {
	c := repo.NewLRUCache(3, 100)
	k1 := repo.CacheKey{OpID: "op1", GitHead: "h1", Kind: "revision", Query: "c1"}
	k2 := repo.CacheKey{OpID: "op1", GitHead: "h1", Kind: "revision", Query: "c2"}
	k3 := repo.CacheKey{OpID: "op1", GitHead: "h1", Kind: "revision", Query: "c3"}
	k4 := repo.CacheKey{OpID: "op1", GitHead: "h1", Kind: "revision", Query: "c4"}

	c.Set(k1, "v1", 30)
	c.Set(k2, "v2", 30)
	c.Set(k3, "v3", 30)
	if c.Len() != 3 || c.Bytes() != 90 {
		t.Fatalf("Len=%d Bytes=%d, want 3/90", c.Len(), c.Bytes())
	}

	// Promote k1 so k2 becomes least-recently-used.
	if v, ok := c.Get(k1); !ok || v != "v1" {
		t.Fatalf("Get(k1) = (%v, %v)", v, ok)
	}

	// Adding k4 exceeds both entry count (4 > 3) and byte budget (120 > 100); k2 must evict first.
	c.Set(k4, "v4", 30)
	if _, ok := c.Get(k2); ok {
		t.Fatal("expected k2 to be evicted")
	}
	if _, ok := c.Get(k1); !ok {
		t.Fatal("expected k1 (recently accessed) to remain")
	}

	// Varying any cache key field isolates lookups.
	for _, alt := range []repo.CacheKey{
		{OpID: "op2", GitHead: "h1", Kind: "revision", Query: "c1"},
		{OpID: "op1", AtOp: "op0", GitHead: "h1", Kind: "revision", Query: "c1"},
		{OpID: "op1", ConfigMtime: 42, GitHead: "h1", Kind: "revision", Query: "c1"},
		{OpID: "op1", GitHead: "h2", Kind: "revision", Query: "c1"},
	} {
		if _, ok := c.Get(alt); ok {
			t.Fatalf("unexpected hit for distinct key %+v", alt)
		}
	}

	// Oversized item (> maxBytes) is skipped without corrupting cache.
	c.Set(repo.CacheKey{Kind: "huge"}, "big", 101)
	if _, ok := c.Get(repo.CacheKey{Kind: "huge"}); ok {
		t.Fatal("oversized item should not be cached")
	}

	c.InvalidateAll()
	if c.Len() != 0 || c.Bytes() != 0 {
		t.Fatalf("after InvalidateAll Len=%d Bytes=%d", c.Len(), c.Bytes())
	}
}

func TestCommandLog_RingBufferAndCallbacks(t *testing.T) {
	cl := repo.NewCommandLog(3)
	var updates int
	cl.SetOnUpdate(func() {
		// Verify safe to read Entries inside OnUpdate (lock not held during callback).
		_ = cl.Entries()
		updates++
	})

	for i := 0; i < 5; i++ {
		cl.Add(repo.CommandEntry{
			Timestamp: time.Now(),
			Command:   fmt.Sprintf("jj cmd %d", i),
			Args:      []string{"cmd", fmt.Sprintf("%d", i)},
			ExitCode:  0,
		})
	}
	if updates != 5 {
		t.Fatalf("updates = %d, want 5", updates)
	}
	entries := cl.Entries()
	if len(entries) != 3 {
		t.Fatalf("len(entries) = %d, want 3", len(entries))
	}
	if entries[0].Command != "jj cmd 2" || entries[2].Command != "jj cmd 4" {
		t.Fatalf("unexpected ring contents: %+v", entries)
	}

	cl.Clear()
	if len(cl.Entries()) != 0 {
		t.Fatalf("expected empty CommandLog after Clear")
	}
}

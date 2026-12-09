package repo

import (
	"container/list"
	"sync"
)

const (
	defaultCacheMaxEntries = 128
	defaultCacheMaxBytes   = 32 << 20 // 32 MiB
)

// CacheKey uniquely scopes cached pure-data results by repository operation,
// active --at-op preview, user config mtime, colocated Git HEAD, and query.
type CacheKey struct {
	OpID        string
	AtOp        string
	ConfigMtime int64
	GitHead     string
	Kind        string
	Query       string
}

type cacheItem struct {
	key   CacheKey
	value any
	size  int64
}

// LRUCache is a bounded thread-safe LRU cache holding pure value structs
// (never live UI widget states).
type LRUCache struct {
	mu         sync.Mutex
	maxEntries int
	maxBytes   int64
	curBytes   int64
	ll         *list.List
	items      map[CacheKey]*list.Element
}

// NewLRUCache returns an LRUCache enforcing maxEntries and maxBytes limits.
func NewLRUCache(maxEntries int, maxBytes int64) *LRUCache {
	if maxEntries <= 0 {
		maxEntries = defaultCacheMaxEntries
	}
	if maxBytes <= 0 {
		maxBytes = defaultCacheMaxBytes
	}
	return &LRUCache{
		maxEntries: maxEntries,
		maxBytes:   maxBytes,
		ll:         list.New(),
		items:      make(map[CacheKey]*list.Element),
	}
}

// Get retrieves key from the cache and promotes it to most-recently-used.
func (c *LRUCache) Get(key CacheKey) (any, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.items[key]; ok {
		c.ll.MoveToFront(elem)
		return elem.Value.(*cacheItem).value, true
	}
	return nil, false
}

// Set inserts or replaces key with value and estimated byte size, evicting old
// entries until both entry-count and byte-size budgets are satisfied.
func (c *LRUCache) Set(key CacheKey, value any, size int64) {
	if c == nil {
		return
	}
	if size < 0 {
		size = 0
	}
	if size > c.maxBytes {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if elem, ok := c.items[key]; ok {
		it := elem.Value.(*cacheItem)
		c.curBytes -= it.size
		it.value = value
		it.size = size
		c.curBytes += size
		c.ll.MoveToFront(elem)
	} else {
		elem := c.ll.PushFront(&cacheItem{key: key, value: value, size: size})
		c.items[key] = elem
		c.curBytes += size
	}

	for c.ll.Len() > c.maxEntries || c.curBytes > c.maxBytes {
		back := c.ll.Back()
		if back == nil {
			break
		}
		it := c.ll.Remove(back).(*cacheItem)
		delete(c.items, it.key)
		c.curBytes -= it.size
	}
}

// InvalidateAll clears every entry from the cache.
func (c *LRUCache) InvalidateAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.ll.Init()
	clear(c.items)
	c.curBytes = 0
	c.mu.Unlock()
}

// Len returns the number of entries currently retained.
func (c *LRUCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	n := c.ll.Len()
	c.mu.Unlock()
	return n
}

// Bytes returns the estimated total payload size retained in the cache.
func (c *LRUCache) Bytes() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	b := c.curBytes
	c.mu.Unlock()
	return b
}

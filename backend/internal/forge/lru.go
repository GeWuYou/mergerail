package forge

import (
	"container/list"
	"sync"
)

// BoundedCache is a thread-safe fixed-capacity LRU cache used by forge adapters
// for label/note mappings and HTTP ETag response bodies.
type BoundedCache[K comparable, V any] struct {
	mu      sync.Mutex
	maxSize int
	order   *list.List
	items   map[K]*list.Element
}

type lruEntry[K comparable, V any] struct {
	key   K
	value V
}

// NewBoundedCache constructs an LRU cache capped at maxSize entries (default 1024 when <= 0).
func NewBoundedCache[K comparable, V any](maxSize int) *BoundedCache[K, V] {
	if maxSize <= 0 {
		maxSize = 1024
	}
	return &BoundedCache[K, V]{
		maxSize: maxSize,
		order:   list.New(),
		items:   make(map[K]*list.Element, min(maxSize, 64)),
	}
}

// Get retrieves key from the cache and marks it most-recently-used.
func (c *BoundedCache[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return zero, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*lruEntry[K, V]).value, true
}

// Set inserts or updates key, evicting the least-recently-used entry when at capacity.
func (c *BoundedCache[K, V]) Set(key K, val V) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		el.Value.(*lruEntry[K, V]).value = val
		c.order.MoveToFront(el)
		return
	}
	if c.order.Len() >= c.maxSize {
		if back := c.order.Back(); back != nil {
			c.order.Remove(back)
			delete(c.items, back.Value.(*lruEntry[K, V]).key)
		}
	}
	el := c.order.PushFront(&lruEntry[K, V]{key: key, value: val})
	c.items[key] = el
}

// Delete removes key from the cache if present.
func (c *BoundedCache[K, V]) Delete(key K) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[key]; ok {
		c.order.Remove(el)
		delete(c.items, key)
	}
}

// Len returns the current number of cached entries.
func (c *BoundedCache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// ETagEntry caches an HTTP response body paired with its ETag header value.
type ETagEntry struct {
	ETag string
	Body []byte
}

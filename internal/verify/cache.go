package verify

import (
	"container/list"
	"encoding/hex"
	"sync"
)

type resultCache struct {
	mu       sync.Mutex
	capacity int
	entries  map[string]*list.Element
	order    *list.List
}

type cacheEntry struct {
	key     string
	receipt Receipt
}

func newResultCache(capacity int) *resultCache {
	if capacity <= 0 {
		capacity = 512
	}
	return &resultCache{
		capacity: capacity,
		entries:  make(map[string]*list.Element),
		order:    list.New(),
	}
}

func cacheKey(provider string, inputFP []byte) string {
	return provider + ":" + hex.EncodeToString(inputFP)
}

func (c *resultCache) Get(key string) (Receipt, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		return Receipt{}, false
	}
	c.order.MoveToFront(element)
	return element.Value.(*cacheEntry).receipt, true
}

func (c *resultCache) Put(key string, receipt Receipt) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		element.Value.(*cacheEntry).receipt = receipt
		c.order.MoveToFront(element)
		return
	}
	entry := &cacheEntry{key: key, receipt: receipt}
	c.entries[key] = c.order.PushFront(entry)
	for len(c.entries) > c.capacity {
		oldest := c.order.Back()
		if oldest == nil {
			return
		}
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*cacheEntry).key)
	}
}

package concurrency

import "sync"

// Merged runs fn at most once at a time for each key. Calls that come while it runs make it run once more, all together.
type Merged struct {
	mu sync.Mutex
	// Holds the keys that run, and whether one was called for again.
	again map[int64]bool
}

func (m *Merged) Go(label string, key int64, fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, running := m.again[key]; running {
		m.again[key] = true
		return
	}
	if m.again == nil {
		m.again = map[int64]bool{}
	}
	m.again[key] = false
	Go(label, func() {
		over := false
		defer func() {
			if !over {
				m.mu.Lock()
				delete(m.again, key)
				m.mu.Unlock()
			}
		}()
		for !over {
			fn()
			over = m.over(key)
		}
	})
}

// over forgets the key in the same step as it finds no other call, or a call in between would be lost.
func (m *Merged) over(key int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.again[key] {
		m.again[key] = false
		return false
	}
	delete(m.again, key)
	return true
}

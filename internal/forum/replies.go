package forum

import (
	"context"
	"sync"
)

// Queue writes to a hot thread before reserving database connections. Only
// active threads have entries. The SQL row lock remains authoritative between
// replicas and for changes by moderators and API clients.
type replyQueues struct {
	mu     sync.Mutex
	topics map[int64]*replyQueue
}
type replyQueue struct {
	slot chan struct{}
	refs int
}

func (q *replyQueues) acquire(ctx context.Context, id int64) (func(), error) {
	q.mu.Lock()
	if q.topics == nil {
		q.topics = make(map[int64]*replyQueue)
	}
	v := q.topics[id]
	if v == nil {
		v = &replyQueue{slot: make(chan struct{}, 1)}
		q.topics[id] = v
	}
	v.refs++
	q.mu.Unlock()
	discard := func() {
		q.mu.Lock()
		v.refs--
		if v.refs == 0 {
			delete(q.topics, id)
		}
		q.mu.Unlock()
	}
	select {
	case <-ctx.Done():
		discard()
		return nil, ctx.Err()
	case v.slot <- struct{}{}:
		return func() { <-v.slot; discard() }, nil
	}
}

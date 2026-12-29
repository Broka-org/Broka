package forum

import (
	"sync"
	"time"
)

type summary struct {
	mu                      sync.Mutex
	revision                int64
	until                   time.Time
	tags, trending, leaders []M
}

func (r *request) loadScope() {
	r.openIDs = map[int64]bool{}
	r.public = map[int64]bool{}
	r.scope = []int64{}
	cats := r.rows("SELECT c.*,s.writable,s.public,s.depth FROM category_scope($1,$2) s JOIN categories c ON c.id=s.cid ORDER BY s.ordering", r.uid, r.level)
	for _, c := range cats {
		id := c["id"].(int64)
		r.scope = append(r.scope, id)
		r.openIDs[id] = c["writable"].(bool)
		r.public[id] = c["public"].(bool)
		c["archived"] = !r.openIDs[id]
	}
	r.data["Cats"] = cats
}

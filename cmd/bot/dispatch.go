package main

import (
	"sync"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// updateDispatcher runs Telegram updates concurrently while keeping each chat
// strictly in order.
//
// Handlers used to run inline in the read loop, so one user's post generation,
// image render or 20 MB upload download stalled every other user's messages
// until it finished. A plain worker pool fixes the stall but breaks ordering: a
// mutex acquired inside each goroutine does not guarantee FIFO, so a wizard's
// steps ("10", then "/skip") can overtake each other. Each chat therefore gets
// its own FIFO queue served by a single goroutine, and a shared semaphore caps
// how many handlers run at once across all chats.
type updateDispatcher struct {
	slots  chan struct{}
	mu     sync.Mutex
	queues map[int64]*chatQueue
	// queueDepth bounds one chat's backlog. When it fills, Submit blocks, which
	// pushes back on the Telegram read loop instead of growing memory.
	queueDepth int
}

// chatQueue is one chat's FIFO backlog. refs counts queued plus in-flight
// updates so the worker can retire the queue (and its goroutine) once the chat
// goes quiet.
type chatQueue struct {
	ch   chan tgbotapi.Update
	refs int
}

// newUpdateDispatcher builds a dispatcher that runs at most concurrency
// handlers at the same time.
func newUpdateDispatcher(concurrency int) *updateDispatcher {
	if concurrency < 1 {
		concurrency = 1
	}
	return &updateDispatcher{
		slots:      make(chan struct{}, concurrency),
		queues:     make(map[int64]*chatQueue),
		queueDepth: 64,
	}
}

// Submit queues an update. key identifies the chat (0 means "no ordering
// needed": the update runs as soon as a slot is free).
func (d *updateDispatcher) Submit(key int64, update tgbotapi.Update, handle func(tgbotapi.Update)) {
	if key == 0 {
		d.slots <- struct{}{}
		go func() {
			defer func() { <-d.slots }()
			handle(update)
		}()
		return
	}

	d.mu.Lock()
	q, ok := d.queues[key]
	if !ok {
		q = &chatQueue{ch: make(chan tgbotapi.Update, d.queueDepth)}
		d.queues[key] = q
		go d.serve(key, q, handle)
	}
	q.refs++
	d.mu.Unlock()

	q.ch <- update
}

// serve drains one chat's queue in order, then retires it.
func (d *updateDispatcher) serve(key int64, q *chatQueue, handle func(tgbotapi.Update)) {
	for update := range q.ch {
		d.slots <- struct{}{}
		handle(update)
		<-d.slots

		d.mu.Lock()
		q.refs--
		if q.refs == 0 {
			// No producer can be holding a reference: Submit increments under
			// the same lock before sending, so a producer that is still queued
			// keeps refs above zero and this branch is not reached.
			delete(d.queues, key)
			close(q.ch)
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
	}
}

// activeChats reports how many chats currently have a worker. Used by tests and
// by the shutdown path to confirm queues drain.
func (d *updateDispatcher) activeChats() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.queues)
}

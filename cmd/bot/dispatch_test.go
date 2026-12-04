package main

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// Updates from one chat must be handled in the order Telegram delivered them:
// a wizard reads its next field from a per-chat state, so "10" overtaking
// "/skip" would silently corrupt the flow.
func TestDispatcherKeepsOneChatInOrder(t *testing.T) {
	d := newUpdateDispatcher(8)
	var (
		mu   sync.Mutex
		seen []int
		done = make(chan struct{})
	)
	const n = 50

	for i := 0; i < n; i++ {
		d.Submit(42, tgbotapi.Update{}, func(u tgbotapi.Update) {
			mu.Lock()
			seen = append(seen, len(seen))
			if len(seen) == n {
				close(done)
			}
			mu.Unlock()
		})
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out handling updates")
	}

	mu.Lock()
	defer mu.Unlock()
	for i, v := range seen {
		if v != i {
			t.Fatalf("update %d handled out of order: got sequence %v", i, seen)
		}
	}
}

// Different chats must not wait for each other: that is the whole point of the
// change (a 20 MB upload download used to block every other user).
func TestDispatcherRunsChatsConcurrently(t *testing.T) {
	d := newUpdateDispatcher(8)
	const chats = 4

	var inFlight, maxSeen int32
	var wg sync.WaitGroup
	wg.Add(chats)
	release := make(chan struct{})

	for c := int64(1); c <= chats; c++ {
		d.Submit(c, tgbotapi.Update{}, func(u tgbotapi.Update) {
			defer wg.Done()
			cur := atomic.AddInt32(&inFlight, 1)
			for {
				prev := atomic.LoadInt32(&maxSeen)
				if cur <= prev || atomic.CompareAndSwapInt32(&maxSeen, prev, cur) {
					break
				}
			}
			<-release
			atomic.AddInt32(&inFlight, -1)
		})
	}

	// All four handlers must be able to run at once; with a per-chat mutex or a
	// single worker this would deadlock and hit the timeout.
	deadline := time.After(5 * time.Second)
	for atomic.LoadInt32(&maxSeen) < chats {
		select {
		case <-deadline:
			t.Fatalf("only %d chats ran at once, want %d", atomic.LoadInt32(&maxSeen), chats)
		default:
			time.Sleep(time.Millisecond)
		}
	}
	close(release)
	wg.Wait()
}

// A chat's queue must be retired once it drains, otherwise the map grows with
// every chat that ever sent a message.
func TestDispatcherRetiresIdleChats(t *testing.T) {
	d := newUpdateDispatcher(4)
	done := make(chan struct{})

	d.Submit(7, tgbotapi.Update{}, func(u tgbotapi.Update) { close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler did not run")
	}

	for i := 0; i < 200; i++ {
		if d.activeChats() == 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("idle chat queue was not retired (active=%d)", d.activeChats())
}

// Keyless updates (pre-checkout queries carry no chat) must still run.
func TestDispatcherHandlesKeylessUpdates(t *testing.T) {
	d := newUpdateDispatcher(2)
	done := make(chan struct{})
	d.Submit(0, tgbotapi.Update{}, func(u tgbotapi.Update) { close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("keyless update was not handled")
	}
}

// The global semaphore must cap concurrency across chats.
func TestDispatcherRespectsConcurrencyCap(t *testing.T) {
	d := newUpdateDispatcher(2)
	var inFlight, maxSeen int32
	var wg sync.WaitGroup
	const chats = 6
	wg.Add(chats)
	release := make(chan struct{})

	for c := int64(1); c <= chats; c++ {
		d.Submit(c, tgbotapi.Update{}, func(u tgbotapi.Update) {
			defer wg.Done()
			cur := atomic.AddInt32(&inFlight, 1)
			for {
				prev := atomic.LoadInt32(&maxSeen)
				if cur <= prev || atomic.CompareAndSwapInt32(&maxSeen, prev, cur) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			atomic.AddInt32(&inFlight, -1)
		})
	}
	go func() {
		time.Sleep(400 * time.Millisecond)
		close(release)
	}()
	wg.Wait()
	_ = release
	if got := atomic.LoadInt32(&maxSeen); got > 2 {
		t.Fatalf("ran %d handlers at once, cap is 2", got)
	}
}

package waa

import (
	"sync"
	"testing"
	"time"
)

func testShardLoop(t *testing.T) *eventLoop {
	t.Helper()
	pool := &shardPool{}
	_, loop, err := pool.acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		loop.close()
		<-loop.exited
	})
	return loop
}

func TestEventLoopReleasesShortTimers(t *testing.T) {
	loop := testShardLoop(t)
	var pending sync.WaitGroup
	pending.Add(1000)
	loop.post(func() {
		for range 1000 {
			loop.schedule(time.Nanosecond, pending.Done)
		}
	})
	done := make(chan struct{})
	go func() { pending.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timer callbacks did not complete")
	}
	loop.shard.mu.Lock()
	remaining := len(loop.tasks)
	loop.shard.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("retained %d expired timers", remaining)
	}
}

func TestEventLoopCloseDropsPendingWork(t *testing.T) {
	loop := testShardLoop(t)
	scheduled := make(chan struct{})
	loop.post(func() {
		loop.schedule(time.Hour, func() { t.Error("closed timer fired") })
		close(scheduled)
	})
	<-scheduled
	loop.close()
	<-loop.exited
	if loop.post(func() {}) {
		t.Fatal("closed loop accepted a job")
	}
	loop.shard.mu.Lock()
	defer loop.shard.mu.Unlock()
	_, registered := loop.shard.vms[loop]
	if len(loop.tasks) != 0 || loop.heapIdx != -1 || registered {
		t.Fatal("closed loop retained pending work")
	}
}

func TestEventLoopCancelsTimerBehindOtherWork(t *testing.T) {
	loop := testShardLoop(t)
	scheduled := make(chan *task, 1)
	loop.post(func() {
		loop.schedule(time.Hour, func() { t.Error("long timer fired early") })
		scheduled <- loop.scheduleCancelable(2*time.Hour, func() { t.Error("canceled timer ran") })
	})
	item := <-scheduled
	loop.cancel(item)
	loop.cancel(item)
	loop.shard.mu.Lock()
	defer loop.shard.mu.Unlock()
	if item.index >= 0 || len(loop.tasks) != 1 {
		t.Fatal("canceled timer remained behind another pending timer")
	}
}

package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunStreamWaitsForStartedAttempts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var started, finished atomic.Int32
	startedCh := make(chan struct{}, 3)
	release := make(chan struct{})
	done := make(chan error, 1)

	go func() {
		done <- RunStream(ctx, RunOptions{Threads: 3, Loops: 5}, func(attemptCtx context.Context, threadIndex, loopIndex int) {
			started.Add(1)
			startedCh <- struct{}{}
			<-release
			finished.Add(1)
		})
	}()

	for i := 0; i < 3; i++ {
		select {
		case <-startedCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d attempts started", started.Load())
		}
	}
	cancel()
	close(release)

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RunStream() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunStream did not wait for started attempts to exit")
	}
	if got := started.Load(); got != 3 {
		t.Errorf("started attempts = %d, want 3; canceled run must not start new loops", got)
	}
	if got := finished.Load(); got != 3 {
		t.Errorf("finished attempts = %d, want 3; RunStream returned before callbacks exited", got)
	}
}

func TestRunStreamUsesZeroBasedIndexes(t *testing.T) {
	type pair struct {
		thread int
		loop   int
	}
	seen := make(chan pair, 4)
	err := RunStream(context.Background(), RunOptions{Threads: 2, Loops: 2}, func(ctx context.Context, threadIndex, loopIndex int) {
		seen <- pair{thread: threadIndex, loop: loopIndex}
	})
	if err != nil {
		t.Fatalf("RunStream() error = %v", err)
	}
	close(seen)
	var attempts []pair
	for item := range seen {
		attempts = append(attempts, item)
	}
	if len(attempts) != 4 {
		t.Fatalf("attempt count = %d, want 4", len(attempts))
	}
	first := map[int]int{}
	second := map[int]int{}
	for _, item := range attempts {
		if item.thread == 0 {
			first[item.loop]++
		} else if item.thread == 1 {
			second[item.loop]++
		} else {
			t.Errorf("thread index = %d, want 0 or 1", item.thread)
		}
	}
	for _, indexes := range []map[int]int{first, second} {
		if indexes[0] != 1 || indexes[1] != 1 {
			t.Errorf("loop indexes = %v, want one attempt each at 0 and 1", indexes)
		}
	}
}

package server

import (
	"context"
	"sync"
	"testing"
	"time"
)

func TestDrainWaitsForRunningStreams(t *testing.T) {
	// Arrange: this is the property that makes a rolling update invisible to
	// people who are working — shutdown must not return while a desktop stream
	// is still carrying frames.
	tracker := NewDrainTracker()
	end := tracker.Begin()

	// Act
	returned := make(chan int, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		returned <- tracker.Wait(ctx)
	}()

	select {
	case <-returned:
		t.Fatal("Wait returned while a stream was still running")
	case <-time.After(150 * time.Millisecond):
	}
	end()

	// Assert
	select {
	case remaining := <-returned:
		if remaining != 0 {
			t.Fatalf("Wait reported %d streams remaining, want 0", remaining)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Wait did not return after the stream ended")
	}
}

func TestDrainReturnsImmediatelyWhenIdle(t *testing.T) {
	// Arrange: a replica with nobody on it must not delay a deploy.
	tracker := NewDrainTracker()

	// Act
	started := time.Now()
	remaining := tracker.Wait(context.Background())

	// Assert
	if remaining != 0 {
		t.Fatalf("remaining = %d, want 0", remaining)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("idle drain took %s, want it immediate", elapsed)
	}
}

func TestDrainGivesUpAndReportsWhoWasCut(t *testing.T) {
	// Arrange: draining is bounded. When the deadline passes the caller needs to
	// know somebody was disconnected rather than believe it drained cleanly.
	tracker := NewDrainTracker()
	defer tracker.Begin()()

	// Act
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	remaining := tracker.Wait(ctx)

	// Assert
	if remaining != 1 {
		t.Fatalf("remaining = %d, want 1", remaining)
	}
}

func TestDrainCountsConcurrentStreams(t *testing.T) {
	// Arrange
	tracker := NewDrainTracker()
	var ends []func()
	for range 50 {
		ends = append(ends, tracker.Begin())
	}
	if got := tracker.Active(); got != 50 {
		t.Fatalf("Active() = %d, want 50", got)
	}

	// Act: end them all at once, as a node draining would
	var group sync.WaitGroup
	for _, end := range ends {
		group.Add(1)
		go func() {
			defer group.Done()
			end()
			// Ending twice must not double-count: the proxy defers both a
			// release and the drain handle, and defers can run more than once
			// across retries.
			end()
		}()
	}
	group.Wait()

	// Assert
	if got := tracker.Active(); got != 0 {
		t.Fatalf("Active() = %d after all streams ended, want 0", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if remaining := tracker.Wait(ctx); remaining != 0 {
		t.Fatalf("Wait() = %d, want 0", remaining)
	}
}

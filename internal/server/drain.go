package server

import (
	"context"
	"sync"
	"time"
)

// DefaultDrainTimeout bounds how long a replica keeps serving desktop streams
// after it has been told to shut down.
//
// Long, because the thing being drained is somebody's working session: cutting
// it to make a deploy finish faster is the exact outcome draining exists to
// avoid. The pod's terminationGracePeriodSeconds must exceed this or the
// kubelet kills the process mid-drain and the wait was pointless.
const DefaultDrainTimeout = 30 * time.Minute

// DrainTracker counts in-flight desktop streams so shutdown can wait for them.
//
// It exists because http.Server.Shutdown does not: once a connection has been
// hijacked for a WebSocket upgrade the server stops tracking it, so a graceful
// shutdown returns immediately while desktop streams are still running, and the
// process exits from under them. Every rolling update therefore disconnected
// every user — which is what made routine deploys look like instability.
type DrainTracker struct {
	mutex   sync.Mutex
	active  int
	drained chan struct{}
	closed  bool
}

func NewDrainTracker() *DrainTracker {
	return &DrainTracker{drained: make(chan struct{})}
}

// Begin registers a stream and returns the function that unregisters it.
func (tracker *DrainTracker) Begin() func() {
	if tracker == nil {
		return func() {}
	}
	tracker.mutex.Lock()
	tracker.active++
	tracker.mutex.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			tracker.mutex.Lock()
			tracker.active--
			shouldSignal := tracker.active <= 0 && !tracker.closed
			if shouldSignal {
				tracker.closed = true
			}
			tracker.mutex.Unlock()
			if shouldSignal {
				close(tracker.drained)
			}
		})
	}
}

func (tracker *DrainTracker) Active() int {
	if tracker == nil {
		return 0
	}
	tracker.mutex.Lock()
	defer tracker.mutex.Unlock()
	return tracker.active
}

// Wait blocks until every stream has ended or the context is done. It reports
// how many streams were still running when it returned, so a caller can say
// plainly whether anybody was cut off.
func (tracker *DrainTracker) Wait(ctx context.Context) int {
	if tracker == nil {
		return 0
	}
	tracker.mutex.Lock()
	if tracker.active <= 0 {
		if !tracker.closed {
			tracker.closed = true
			close(tracker.drained)
		}
		tracker.mutex.Unlock()
		return 0
	}
	tracker.mutex.Unlock()

	select {
	case <-tracker.drained:
		return 0
	case <-ctx.Done():
		return tracker.Active()
	}
}

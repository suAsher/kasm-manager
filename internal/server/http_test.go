package server

import (
	"context"
	"net/http"
	"sync"
	"testing"
)

func TestRunHTTPShutsDownWhenContextStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	fake := &fakeHTTPServer{
		started: make(chan struct{}),
		stopped: make(chan struct{}),
	}
	result := make(chan error, 1)
	go func() {
		result <- RunHTTP(ctx, fake)
	}()
	<-fake.started
	cancel()

	if err := <-result; err != nil {
		t.Fatalf("RunHTTP() error = %v", err)
	}
	if !fake.shutdownCalled {
		t.Fatal("Shutdown() was not called")
	}
}

type fakeHTTPServer struct {
	once           sync.Once
	started        chan struct{}
	stopped        chan struct{}
	shutdownCalled bool
}

func (server *fakeHTTPServer) ListenAndServe() error {
	server.once.Do(func() { close(server.started) })
	<-server.stopped
	return http.ErrServerClosed
}

func (server *fakeHTTPServer) Shutdown(context.Context) error {
	server.shutdownCalled = true
	close(server.stopped)
	return nil
}

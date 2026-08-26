package server

import (
	"bufio"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// hijackThroughUnwrapOnly is a middleware-style wrapper that exposes the real
// writer only through Unwrap, which is what the router actually hands the proxy.
// A wrapper that reaches for the Hijacker by type assertion finds nothing here.
type hijackThroughUnwrapOnly struct {
	http.ResponseWriter
}

func (writer hijackThroughUnwrapOnly) Unwrap() http.ResponseWriter {
	return writer.ResponseWriter
}

func TestStreamActivityCountsBytesOnAHijackedConnection(t *testing.T) {
	// Arrange: counting has to survive the protocol switch, since everything a
	// desktop sends happens after it.
	activity := newStreamActivity()
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		defer close(done)
		wrapped := activity.wrap(hijackThroughUnwrapOnly{ResponseWriter: writer})
		connection, buffered, err := http.NewResponseController(wrapped).Hijack()
		if err != nil {
			t.Errorf("Hijack() error = %v", err)
			return
		}
		defer connection.Close()
		writeStreamBytes(t, connection, buffered)
	}))
	defer server.Close()

	// Act
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	defer response.Body.Close()
	<-done

	// Assert
	if !activity.movedSinceLastCheck() {
		t.Fatal("no traffic was observed on a connection that carried bytes")
	}
	if activity.movedSinceLastCheck() {
		t.Fatal("traffic was reported twice for the same bytes")
	}
}

func writeStreamBytes(t *testing.T, connection net.Conn, buffered *bufio.ReadWriter) {
	t.Helper()
	if _, err := buffered.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\n"); err != nil {
		t.Errorf("write headers: %v", err)
		return
	}
	if err := buffered.Flush(); err != nil {
		t.Errorf("flush: %v", err)
		return
	}
	if _, err := connection.Write([]byte("frame")); err != nil {
		t.Errorf("write frame: %v", err)
	}
}

func TestStreamActivityReportsNothingOnAnIdleStream(t *testing.T) {
	// Arrange: this is the case the operator console acts on — a seat held with
	// nothing moving behind it.
	activity := newStreamActivity()

	// Act & Assert
	if activity.movedSinceLastCheck() {
		t.Fatal("a stream that carried nothing was reported as active")
	}
}

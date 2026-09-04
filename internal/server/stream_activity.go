package server

import (
	"bufio"
	"net"
	"net/http"
	"sync/atomic"
)

// countingResponseWriter observes how much a desktop stream actually carries.
//
// A lease says somebody holds a desktop; it cannot say whether anything is
// flowing over the connection. The difference matters to whoever is trying to
// help: a desktop held by a person reading a static image looks exactly like one
// held by a browser that died in a way the network has not noticed yet, and the
// only remedy available — restart, losing the desktop's contents — is the wrong
// answer for the first case.
//
// Counting happens after the WebSocket upgrade, which is why it hooks Hijack
// rather than Write: once the connection is hijacked the ResponseWriter sees
// nothing more.
type countingResponseWriter struct {
	http.ResponseWriter
	activity *streamActivity
}

func (writer *countingResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	// Through a ResponseController rather than a type assertion, because by the
	// time a request reaches here it has passed through middleware that wraps the
	// writer and exposes the original only via Unwrap. Asserting directly finds no
	// Hijacker on that wrapper and fails the upgrade — which is exactly how this
	// was caught: every desktop stream died the moment it tried to switch
	// protocols.
	connection, buffered, err := http.NewResponseController(writer.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	return &countingConn{Conn: connection, activity: writer.activity}, buffered, nil
}

// Unwrap keeps http.ResponseController working through this wrapper, which the
// desktop path relies on to clear the server's write deadline.
func (writer *countingResponseWriter) Unwrap() http.ResponseWriter {
	return writer.ResponseWriter
}

// countingConn is the viewer's connection, so a Read carries what the person
// sent and a Write carries what the desktop drew. Keeping the two apart is the
// whole point: a desktop whose X loop has deadlocked still accepts input and
// still looks busy on a combined counter, while its screen never changes again.
type countingConn struct {
	net.Conn
	activity *streamActivity
}

func (connection *countingConn) Read(buffer []byte) (int, error) {
	read, err := connection.Conn.Read(buffer)
	if read > 0 {
		connection.activity.fromClient.Add(int64(read))
	}
	return read, err
}

func (connection *countingConn) Write(buffer []byte) (int, error) {
	written, err := connection.Conn.Write(buffer)
	if written > 0 {
		connection.activity.toClient.Add(int64(written))
	}
	return written, err
}

// streamActivity reports what has moved on a stream since it was last asked,
// separately in each direction.
type streamActivity struct {
	fromClient atomic.Int64
	toClient   atomic.Int64
	seenFrom   int64
	seenTo     int64
}

func newStreamActivity() *streamActivity {
	return &streamActivity{}
}

func (activity *streamActivity) wrap(writer http.ResponseWriter) http.ResponseWriter {
	return &countingResponseWriter{ResponseWriter: writer, activity: activity}
}

// movedSinceLastCheck consumes the counters: it reports what flowed since the
// previous call and resets the marks. Only the heartbeat calls it, so there is a
// single consumer and no need to coordinate.
//
// "The person is sending and the desktop is answering with nothing" is the
// signature of a deadlocked KasmVNC — the case where a viewer sits in front of a
// frozen screen while every other signal says the desktop is healthy.
func (activity *streamActivity) movedSinceLastCheck() (fromClient bool, toClient bool) {
	if activity == nil {
		return false, false
	}
	from := activity.fromClient.Load()
	to := activity.toClient.Load()
	fromClient = from > activity.seenFrom
	toClient = to > activity.seenTo
	activity.seenFrom = from
	activity.seenTo = to
	return fromClient, toClient
}

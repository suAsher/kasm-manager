package builders

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func addressPort(t *testing.T, address string) int32 {
	t.Helper()
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatalf("SplitHostPort() error = %v", err)
	}
	parsed, err := strconv.Atoi(port)
	if err != nil {
		t.Fatalf("Atoi() error = %v", err)
	}
	return int32(parsed)
}

// answersUnauthorised behaves like KasmVNC does for an unauthenticated request,
// and then drops the connection rather than closing it politely.
func answersUnauthorised(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(
		func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("WWW-Authenticate", `Basic realm="KasmVNC"`)
			writer.WriteHeader(http.StatusUnauthorized)
			// Send the answer, then drop the connection without the usual
			// courtesies. That combination is what makes curl report an error on
			// a desktop that answered perfectly well.
			_ = http.NewResponseController(writer).Flush()
			panic(http.ErrAbortHandler)
		},
	))
	server.Config.ErrorLog = nil
	t.Cleanup(server.Close)
	return server
}

// acceptsAndIgnores is a deadlocked desktop: the kernel completes the handshake,
// the process never answers. A TCP probe passes against this.
func acceptsAndIgnores(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

func runProbe(t *testing.T, port int32) error {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is unavailable here; the probe runs inside the workspace image, which has it")
	}
	command := httpProbeCommand(port)
	process := exec.Command(command[0], command[1:]...)
	process.WaitDelay = time.Second
	return process.Run()
}

func TestHTTPProbeTreatsAnUnauthorisedAnswerAsHealthy(t *testing.T) {
	// Arrange: KasmVNC answers 401 and hangs up abruptly. Judging health by
	// curl's exit status would call this desktop dead — and restart-loop every
	// desktop in the cluster.
	server := answersUnauthorised(t)

	// Act
	err := runProbe(t, addressPort(t, server.Listener.Addr().String()))

	// Assert
	if err != nil {
		t.Fatalf("probe failed against a desktop that answered 401: %v", err)
	}
}

func TestHTTPProbeFailsWhenNothingAnswers(t *testing.T) {
	// Arrange
	listener := acceptsAndIgnores(t)

	// Act
	err := runProbe(t, addressPort(t, listener.Addr().String()))

	// Assert
	if err == nil {
		t.Fatal("probe passed against a desktop that accepted the connection and never answered")
	}
}

func TestHTTPProbeCommandDoesNotJudgeByExitStatus(t *testing.T) {
	// Arrange & Act
	command := strings.Join(httpProbeCommand(6901), " ")

	// Assert
	if !strings.Contains(command, "http_code") {
		t.Fatalf("probe command = %q, want it to inspect the status code", command)
	}
	if !strings.Contains(command, "000") {
		t.Fatalf("probe command = %q, want it to treat 000 as the failure case", command)
	}
}

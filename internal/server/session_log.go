package server

import (
	"log/slog"
	"time"
)

// SessionEvent is one line in the record of who was on which desktop.
//
// It exists because the system previously kept no account of itself. Working out
// why people were being disconnected meant guessing — idle timeouts, CPU
// contention, stale leases, bandwidth were each suspected and ruled out in turn
// before the real cause (a full disk evicting pods) was found. None of that
// required cleverness, only records.
//
// Deliberately free of anything that identifies a person beyond where they
// connected from: the portal has no user accounts, and the holder token is an
// opaque value that grants nothing but would look like an identity if logged in
// full.
type SessionEvent struct {
	Namespace string
	Workspace string
	// Holder is truncated: enough to correlate two events as the same browser,
	// not enough to replay as a cookie value.
	Holder   string
	ClientIP string
	// Outcome says what happened, in the vocabulary of the question being asked
	// after the fact: was somebody let in, turned away, or disconnected.
	Outcome string
	// Duration is set on release, so "how long was that session" is answerable
	// without joining two lines together.
	Duration time.Duration
}

const (
	sessionOutcomeStarted = "started"
	sessionOutcomeRefused = "refused"
	sessionOutcomeEnded   = "ended"
	// sessionOutcomeDisplaced covers a stream that lost its seat while running:
	// the holder stopped renewing and somebody else took over. Distinct from a
	// normal end because it is the shape of a problem, not of a person leaving.
	sessionOutcomeDisplaced = "displaced"
	// sessionOutcomeReleased is an operator taking a seat back by hand. Logged
	// because it is a human overriding the system's own judgement, which is
	// exactly the kind of event worth being able to look up afterwards.
	sessionOutcomeReleased = "released"
)

// holderPrefix shortens the browser token for correlation without logging a
// value that is, in effect, a session credential.
func holderPrefix(holder string) string {
	const keep = 8
	if len(holder) <= keep {
		return holder
	}
	return holder[:keep]
}

func logSessionEvent(event SessionEvent) {
	attributes := []any{
		"workspace", event.Namespace + "/" + event.Workspace,
		"outcome", event.Outcome,
		"holder", holderPrefix(event.Holder),
	}
	if event.ClientIP != "" {
		attributes = append(attributes, "client", event.ClientIP)
	}
	if event.Duration > 0 {
		attributes = append(attributes, "durationSeconds", int(event.Duration.Seconds()))
	}
	slog.Info("desktop session", attributes...)
}

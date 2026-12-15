package remote

import (
	"context"
	"errors"
	"math/rand/v2"
	"time"
)

// Backoff spaces out attempts to reach a machine: Min after the first
// failure, doubling up to Max, each wait moved up to Jitter of itself either
// way so many windows do not retry in step.
type Backoff struct {
	Min, Max time.Duration
	Jitter   float64
}

// DefaultBackoff waits 1s, 2s, 4s… up to 30s, give or take a fifth.
var DefaultBackoff = Backoff{Min: time.Second, Max: 30 * time.Second, Jitter: 0.2}

// Delay is the wait before attempt number attempt+1, after attempt failures.
// random returns a number in [0, 1); nil uses a random source.
func (b Backoff) Delay(attempt int, random func() float64) time.Duration {
	if attempt < 1 {
		return 0
	}
	delay := b.Min
	for i := 1; i < attempt && delay < b.Max; i++ {
		delay *= 2
	}
	delay = min(delay, b.Max)
	if b.Jitter > 0 {
		if random == nil {
			random = rand.Float64
		}
		delay = time.Duration(float64(delay) * (1 - b.Jitter + 2*b.Jitter*random()))
	}
	return delay
}

// Retryable says whether trying again later may connect: the machine could
// not be reached, or the connection dropped. A refused login, an unknown
// host key, a missing or incompatible ais, and wrong settings need the
// user first.
func Retryable(err error) bool {
	var remoteErr *Error
	if !errors.As(err, &remoteErr) {
		return false
	}
	switch remoteErr.Kind {
	case KindUnreachable, KindLost, KindFailed:
		return true
	}
	return false
}

// Attempt reports a failed attempt to reconnect, and the wait before the next.
type Attempt struct {
	Number int
	Err    error
	Wait   time.Duration
}

// Reconnect dials until it connects, an error needs the user, or ctx ends.
// Between attempts it waits as b says; a value on now cuts a wait short, as
// when the Mac wakes or a network comes back. report hears each failure.
func Reconnect(ctx context.Context, dial func(context.Context) (*Conn, error), b Backoff, now <-chan struct{}, report func(Attempt)) (*Conn, error) {
	for attempt := 1; ; attempt++ {
		conn, err := dial(ctx)
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !Retryable(err) {
			return nil, err
		}
		wait := b.Delay(attempt, nil)
		if report != nil {
			report(Attempt{Number: attempt, Err: err, Wait: wait})
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-now:
			timer.Stop()
		case <-timer.C:
		}
	}
}

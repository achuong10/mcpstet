package guard

import (
	"context"
	"strings"
	"sync"
	"time"
)

const (
	notifyTimeout = 5 * time.Second
	// notifyDelay gathers the pages of one tool list into one notification.
	notifyDelay = time.Second
)

// notifyEvery is how long a server has to wait for its next notification.
var notifyEvery = 7 * 24 * time.Hour

// reminder notifies the user about what is frozen.
type reminder struct {
	note func(format string, args ...any)
	// due returns the notification to show now, if any, and how long to wait
	// before asking again, or 0.
	due func(now time.Time) (text string, again time.Duration)
	// told records that one was shown.
	told func(at time.Time)

	mu      sync.Mutex
	timer   *time.Timer
	at      time.Time // when the timer ends
	closed  bool
	running sync.WaitGroup // of what timers started

	// showing is held while a notification is shown, and guards last, the time
	// of the latest one.
	showing sync.Mutex
	last    time.Time
}

// showNotification can be replaced in tests.
var showNotification = func(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	cmd, err := notifyCommand(ctx, text)
	if err != nil {
		return err
	}
	return cmd.Run()
}

// in looks for something to say after a delay, or before if that is planned
// already.
func (r *reminder) in(delay time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := time.Now().Add(delay)
	if r.closed || r.timer != nil && !at.Before(r.at) {
		return
	}
	if r.timer != nil {
		r.timer.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		r.mu.Lock()
		current := r.timer == timer
		if current {
			r.timer = nil
			r.running.Add(1)
		}
		r.mu.Unlock()
		if current {
			defer r.running.Done()
			r.look()
		}
	})
	r.timer, r.at = timer, at
}

// look shows what is due.
func (r *reminder) look() {
	r.showing.Lock()
	defer r.showing.Unlock()
	now := time.Now()
	if !r.last.IsZero() && now.Sub(r.last) < notifyEvery {
		r.in(notifyEvery - now.Sub(r.last))
		return
	}
	text, again := r.due(now)
	if again > 0 {
		r.in(again)
	}
	if text == "" {
		return
	}
	if err := showNotification(text); err != nil {
		r.note("cannot show a notification: %v", err)
		return
	}
	r.last = now
	r.told(now)
}

// close shows what is due by now and waits until that is done.
func (r *reminder) close() {
	r.mu.Lock()
	planned := r.timer != nil
	if planned {
		r.timer.Stop()
	}
	r.timer, r.closed = nil, true
	r.mu.Unlock()
	r.running.Wait()
	if planned {
		r.look()
	}
}

// replaceText puts a notification into a script. The text has only characters
// that mean nothing in one, and this drops any other.
func replaceText(script, text string) string {
	safe := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" .:_-", r) {
			return r
		}
		return -1
	}, text)
	return strings.Replace(script, "TEXT", safe, 1)
}

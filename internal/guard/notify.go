package guard

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/achuong10/mcpstet/internal/gate"
)

const (
	notifyTimeout = 5 * time.Second
	// notifyDelay gathers the pages of one tool list into one notification.
	notifyDelay = time.Second
)

// notifier tells the user about held changes. Its texts are fixed apart from
// a count and the id, so nothing a server wrote reaches another program.
type notifier struct {
	id   string
	on   bool
	note func(format string, args ...any)
	// told records that the user was notified about these held changes.
	told func(gate.Held)

	mu    sync.Mutex
	timer *time.Timer
	held  gate.Held
	sent  sync.WaitGroup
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

func newNotifier(id string, on bool, note func(string, ...any), told func(gate.Held)) *notifier {
	return &notifier{id: id, on: on, note: note, told: told}
}

// holding says which changes wait now.
func (n *notifier) holding(held gate.Held, delay time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.held = held
	if n.timer == nil {
		n.timer = time.AfterFunc(delay, n.sendHolding)
	}
}

func (n *notifier) sendHolding() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.timer == nil {
		return
	}
	n.timer = nil
	changes := "1 change"
	if count := n.held.Count(); count != 1 {
		changes = fmt.Sprintf("%d changes", count)
	}
	n.send(fmt.Sprintf("MCPstet is holding %s from %s. Run: mcpstet guard review %s", changes, n.id, n.id), n.held)
}

func (n *notifier) blocked(held gate.Held) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.timer != nil {
		n.timer.Stop()
		n.timer = nil
	}
	n.send(fmt.Sprintf("MCPstet blocked %s: a change looks dangerous. Run: mcpstet guard review %s", n.id, n.id), held)
}

// send runs with n.mu held and does not wait for the notification.
func (n *notifier) send(text string, held gate.Held) {
	n.note("%s", text)
	if !n.on {
		return
	}
	n.sent.Add(1)
	go func() {
		defer n.sent.Done()
		if err := showNotification(text); err != nil {
			n.note("cannot show a notification: %v", err)
			return
		}
		n.told(held)
	}()
}

// flush sends what is still waiting and lets every notification finish.
func (n *notifier) flush() {
	n.sendHolding()
	n.sent.Wait()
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

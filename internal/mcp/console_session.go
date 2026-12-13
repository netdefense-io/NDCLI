package mcp

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/netdefense-io/NDCLI/internal/pathfinder"
)

const (
	// consoleSessionIdleTimeout is how long a session may be idle before the
	// background reaper closes it to prevent relay leaks.
	consoleSessionIdleTimeout = 30 * time.Minute

	// consoleReaperInterval is how often the background reaper wakes up to
	// scan for idle sessions.
	consoleReaperInterval = 5 * time.Minute
)

// consoleSession holds a single live exec-stream connection to a device.
// The mu field serialises Exec calls so the exec stream never has two
// in-flight commands simultaneously (wire-contract requirement).
type consoleSession struct {
	sessionID string
	org       string
	device    string
	openedAt  time.Time

	handle *pathfinder.ExecHandle

	// transport is what the session runs on. path is how a direct-peer
	// session reaches its device: 0 not known yet, 1 direct, 2 relayed.
	transport string
	path      atomic.Int32
	// pathKnown, when set, is closed at the first path report.
	pathKnown chan struct{}
	pathOnce  sync.Once

	// mu serialises Exec calls for this session.
	mu sync.Mutex

	// actMu guards lastActivity independently of mu (and of the manager's
	// map lock) so the idle reaper and console_list can read the timestamp
	// without blocking on, or racing with, an in-flight Exec call.
	actMu        sync.Mutex
	lastActivity time.Time
}

// lock takes mu, or returns ctx's error if ctx ends first. The caller unlocks
// mu on a nil return.
func (s *consoleSession) lock(ctx context.Context) error {
	acquired := make(chan struct{})
	go func() {
		s.mu.Lock()
		close(acquired)
	}()
	select {
	case <-acquired:
		return nil
	case <-ctx.Done():
		select {
		case <-acquired:
			return nil
		default:
		}
		go func() {
			<-acquired
			s.mu.Unlock()
		}()
		return ctx.Err()
	}
}

// updateActivity records the current time as the session's last-activity
// timestamp. Safe to call concurrently with reapIdle / getLastActivity —
// guarded by actMu, independent of the Exec-serialising mu.
func (s *consoleSession) updateActivity() {
	s.actMu.Lock()
	s.lastActivity = time.Now()
	s.actMu.Unlock()
}

// getLastActivity returns the session's last-activity timestamp, guarded by
// actMu so it never races with a concurrent updateActivity.
func (s *consoleSession) getLastActivity() time.Time {
	s.actMu.Lock()
	defer s.actMu.Unlock()
	return s.lastActivity
}

// ConsoleSessionManager keeps all live console sessions for the lifetime of
// the MCP server process. It is attached to the Server struct and its Close
// method is called on MCP shutdown.
type ConsoleSessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*consoleSession
	reserved int
	done     chan struct{}

	// closed remembers why recently ended sessions went away, so a later
	// call gets the reason instead of a bare "not found".
	closed      map[string]string
	closedOrder []string
}

const maxClosedSessionsRemembered = 100

// maxConsoleSessions caps the console sessions one MCP server holds, open or
// still connecting. Each keeps a relay connection, its goroutines and a stream
// buffer of 100000 frames.
const maxConsoleSessions = 8

// reserve takes a slot for a console_open about to connect, or reports false
// when open and connecting sessions already reach maxConsoleSessions. The
// caller releases the slot when the open ends, after Add on success.
func (m *ConsoleSessionManager) reserve() (release func(), ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sessions)+m.reserved >= maxConsoleSessions {
		return nil, false
	}
	m.reserved++
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			m.reserved--
			m.mu.Unlock()
		})
	}, true
}

// newConsoleSessionManager creates and starts the manager, including the
// background idle reaper goroutine.
func newConsoleSessionManager() *ConsoleSessionManager {
	m := &ConsoleSessionManager{
		sessions: make(map[string]*consoleSession),
		closed:   make(map[string]string),
		done:     make(chan struct{}),
	}
	go m.reaperLoop()
	return m
}

// Add registers a new session. The sessionID must be unique (caller generates
// a UUID before calling).
func (m *ConsoleSessionManager) Add(sess *consoleSession) {
	m.mu.Lock()
	m.sessions[sess.sessionID] = sess
	m.mu.Unlock()
	go m.watch(sess)
}

// watch removes the session when the relay or the device ends it, keeping the
// reason for later calls.
func (m *ConsoleSessionManager) watch(sess *consoleSession) {
	select {
	case <-sess.handle.Done():
	case <-m.done:
		return
	}
	reason := sess.handle.EndReason()
	if reason == "" {
		reason = "exec stream closed by the device"
	}
	m.removeWithReason(sess.sessionID, reason)
}

func (m *ConsoleSessionManager) rememberClosed(id, reason string) {
	m.closed[id] = reason
	m.closedOrder = append(m.closedOrder, id)
	if len(m.closedOrder) > maxClosedSessionsRemembered {
		delete(m.closed, m.closedOrder[0])
		m.closedOrder = m.closedOrder[1:]
	}
}

// removeWithReason is Remove for a session that ended on its own: it records
// the reason so Get can report it.
func (m *ConsoleSessionManager) removeWithReason(sessionID, reason string) bool {
	m.mu.Lock()
	sess := m.sessions[sessionID]
	if sess != nil {
		delete(m.sessions, sessionID)
		m.rememberClosed(sessionID, reason)
	}
	m.mu.Unlock()
	if sess == nil {
		return false
	}
	sess.handle.Close()
	return true
}

// Get retrieves a session by ID. Returns (nil, error) if not found.
func (m *ConsoleSessionManager) Get(sessionID string) (*consoleSession, error) {
	m.mu.RLock()
	sess := m.sessions[sessionID]
	reason, wasClosed := m.closed[sessionID]
	m.mu.RUnlock()
	if sess == nil && wasClosed {
		return nil, &ToolError{
			Code:    "SESSION_CLOSED",
			Message: fmt.Sprintf("console session %q ended: %s. Open a new session with console_open.", sessionID, reason),
		}
	}
	if sess == nil {
		return nil, &ToolError{
			Code:    "SESSION_NOT_FOUND",
			Message: fmt.Sprintf("console session %q not found (may have expired or been closed)", sessionID),
		}
	}
	return sess, nil
}

// Remove closes and removes a session by ID. Idempotent: returns false if the
// session was already removed.
func (m *ConsoleSessionManager) Remove(sessionID string) bool {
	m.mu.Lock()
	sess := m.sessions[sessionID]
	if sess != nil {
		delete(m.sessions, sessionID)
	}
	m.mu.Unlock()

	if sess == nil {
		return false
	}
	sess.handle.Close()
	return true
}

// List returns a snapshot of all active sessions ordered by open time
// (implementation returns map iteration order, which is randomised; the
// caller may sort if needed).
func (m *ConsoleSessionManager) List() []*consoleSession {
	m.mu.RLock()
	out := make([]*consoleSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	m.mu.RUnlock()
	return out
}

// CloseAll closes all active sessions. Called on MCP server shutdown.
func (m *ConsoleSessionManager) CloseAll() {
	close(m.done) // stop the reaper

	m.mu.Lock()
	sessions := m.sessions
	m.sessions = make(map[string]*consoleSession)
	m.mu.Unlock()

	for _, sess := range sessions {
		sess.handle.Close()
	}
}

// reaperLoop wakes up every consoleReaperInterval and closes sessions that
// have been idle for longer than consoleSessionIdleTimeout.
func (m *ConsoleSessionManager) reaperLoop() {
	ticker := time.NewTicker(consoleReaperInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.done:
			return
		case <-ticker.C:
			m.reapIdle()
		}
	}
}

func (m *ConsoleSessionManager) reapIdle() {
	cutoff := time.Now().Add(-consoleSessionIdleTimeout)

	// Collect idle IDs under a read lock first to minimise lock contention.
	m.mu.RLock()
	var idle []string
	for id, sess := range m.sessions {
		if sess.getLastActivity().Before(cutoff) {
			idle = append(idle, id)
		}
	}
	m.mu.RUnlock()

	for _, id := range idle {
		m.removeWithReason(id, "closed after 30 minutes without activity")
	}
}

// setPath records how a direct-peer session reaches its device.
func (c *consoleSession) setPath(direct bool) {
	if direct {
		c.path.Store(1)
	} else {
		c.path.Store(2)
	}
	if c.pathKnown != nil {
		c.pathOnce.Do(func() { close(c.pathKnown) })
	}
}

// consolePathWait is how long console_open waits for a direct-peer session's
// first path report, which follows the connect closely. A variable so tests
// can shorten it.
var consolePathWait = 2 * time.Second

// awaitPath waits, at most consolePathWait, for the first path report.
func (c *consoleSession) awaitPath(ctx context.Context) {
	if c.pathKnown == nil {
		return
	}
	timer := time.NewTimer(consolePathWait)
	defer timer.Stop()
	select {
	case <-c.pathKnown:
	case <-timer.C:
	case <-ctx.Done():
	}
}

// pathValue is the path as the tools return it: "direct", "relayed", or nil
// while it is not known, as it always is on the websocket relay.
func (c *consoleSession) pathValue() interface{} {
	switch c.path.Load() {
	case 1:
		return "direct"
	case 2:
		return "relayed"
	}
	return nil
}

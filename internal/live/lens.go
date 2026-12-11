package live

import (
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"
)

// Lens carries what an agent asks about from the MCP server to the viewer in
// the same process (the agent lens): every tool call becomes an Event naming
// the nodes its answer covers, so the viewer can light them up.
//
// A tool call never waits for a viewer: a subscriber that falls behind
// loses events. The lens is off until a process that runs both the MCP
// server and the viewer turns it on, so plain mcp mode pays nothing for it.
type Lens struct {
	on atomic.Bool

	mu   sync.Mutex
	seq  int64
	hist []Event // the last histSize events, oldest first
	subs map[chan Event]struct{}
}

const (
	histSize = 64 // events replayed to a viewer that connects late
	subBuf   = 64 // events a subscriber may fall behind before losing some
)

// LensNode is one node an event touches. ID is the identity QName, so the
// event stays meaningful after a reindex renumbers the graph.
type LensNode struct {
	ID    string `json:"id"`
	Name  string `json:"name"`            // display name
	Pkg   string `json:"pkg,omitempty"`   // display path of its package; for a package, itself
	Focus bool   `json:"focus,omitempty"` // what the call asked about, as opposed to what it returned
	Ext   bool   `json:"ext,omitempty"`   // outside the module (net/http.Handler): never drawn
}

// Event is one agent tool call.
type Event struct {
	Seq    int64           `json:"seq"`
	Time   int64           `json:"time"` // Unix milliseconds
	Tool   string          `json:"tool"`
	Args   json.RawMessage `json:"args,omitempty"` // the call's arguments as JSON
	OK     bool            `json:"ok"`             // false when a name did not resolve or the call failed
	Tokens int             `json:"tokens"`         // estimated size of the answer
	Nodes  []LensNode      `json:"nodes"`
	More   int             `json:"more,omitempty"` // nodes left out by the per-event cap
}

// Lens returns the index's lens.
func (x *Index) Lens() *Lens { return &x.lens }

// Enable turns the lens on. Call it when a viewer runs in the same process
// as the MCP server.
func (l *Lens) Enable() { l.on.Store(true) }

// On reports whether tool calls should be published.
func (l *Lens) On() bool { return l.on.Load() }

// Publish numbers ev, keeps it in the history and hands it to every
// subscriber that has room. It does nothing while the lens is off.
func (l *Lens) Publish(ev Event) {
	if !l.On() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	ev.Seq = l.seq
	if ev.Time == 0 {
		ev.Time = time.Now().UnixMilli()
	}
	if ev.Nodes == nil {
		ev.Nodes = []LensNode{}
	}
	if len(l.hist) == histSize {
		copy(l.hist, l.hist[1:])
		l.hist = l.hist[:histSize-1]
	}
	l.hist = append(l.hist, ev)
	for ch := range l.subs {
		select {
		case ch <- ev:
		default: // a slow viewer loses this event; the agent never waits
		}
	}
}

// Subscribe returns the kept events numbered after `after` (0 for all of
// them) and a channel of the events published from now on, with no gap and
// no repeat between the two. cancel unsubscribes; the channel is not closed.
func (l *Lens) Subscribe(after int64) (past []Event, ch <-chan Event, cancel func()) {
	c := make(chan Event, subBuf)
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, ev := range l.hist {
		if ev.Seq > after {
			past = append(past, ev)
		}
	}
	if l.subs == nil {
		l.subs = map[chan Event]struct{}{}
	}
	l.subs[c] = struct{}{}
	return past, c, func() {
		l.mu.Lock()
		delete(l.subs, c)
		l.mu.Unlock()
	}
}

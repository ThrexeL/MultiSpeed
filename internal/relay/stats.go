package relay

import (
	"net/netip"
	"sort"
	"time"

	"github.com/ThrexeL/MultiSpeed/internal/bond"
)

// SessionStats is a point-in-time view of one relay session. It exists for
// operational visibility: a relay operator can see how many paths a client has
// established and whether each one is still passing traffic, without attaching
// a debugger or reading the log.
type SessionStats struct {
	Client    string
	SessionID uint64
	Active    bool
	TunnelIP  netip.Addr
	LastSeen  time.Time
	Paths     []bond.Snapshot
}

// statsSnapshot is the immutable value published to readers.
type statsSnapshot struct {
	sessions []SessionStats
}

// publishStats rebuilds the published view. It must only be called from the
// goroutine that owns the session table (the one running Run), because the
// session, path, and order fields it reads are not otherwise synchronized.
//
// Publishing one atomic pointer keeps Stats free of locks, so a reader can
// never block the data path and the data path can never block a reader.
func (r *Relay) publishStats(now time.Time) {
	out := make([]SessionStats, 0, len(r.sessions))
	for _, s := range r.sessions {
		if s == nil {
			continue
		}
		entry := SessionStats{
			Client:    s.client.name,
			SessionID: s.id,
			Active:    s.active,
			TunnelIP:  s.client.address,
			LastSeen:  s.lastSeen,
			Paths:     make([]bond.Snapshot, 0, len(s.order)),
		}
		for _, id := range s.order {
			cp := s.paths[id]
			if cp == nil {
				continue
			}
			snap := cp.stats.Snapshot(now)
			// The client never reports its link type to the relay, so prefer
			// the name the client sent in PathHello when one arrived.
			if cp.name != "" {
				snap.Name = cp.name
			}
			entry.Paths = append(entry.Paths, snap)
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	r.stats.Store(&statsSnapshot{sessions: out})
}

// Sessions returns the last published view of the relay's sessions. The result
// is a copy; mutating it does not affect the relay. The view is refreshed once
// per housekeeping tick and whenever a session is promoted or removed, so it
// can lag the live session table by up to one tick.
func (r *Relay) Sessions() []SessionStats {
	snap := r.stats.Load()
	if snap == nil {
		return nil
	}
	out := make([]SessionStats, len(snap.sessions))
	copy(out, snap.sessions)
	for i := range out {
		paths := make([]bond.Snapshot, len(snap.sessions[i].Paths))
		copy(paths, snap.sessions[i].Paths)
		out[i].Paths = paths
	}
	return out
}

// ActiveSessions counts published sessions that have completed a handshake.
func (r *Relay) ActiveSessions() int {
	snap := r.stats.Load()
	if snap == nil {
		return 0
	}
	n := 0
	for _, s := range snap.sessions {
		if s.Active {
			n++
		}
	}
	return n
}

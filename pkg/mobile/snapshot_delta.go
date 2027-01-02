package mobile

import (
	"hash/fnv"
	"strings"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// sessionDeltaTrack remembers what this Bridge last sent for one session so a
// later partial snapshot can carry only new or changed messages and thoughts.
// Full message text is retained only while that message is still streaming.
type sessionDeltaTrack struct {
	lastSentRev uint64
	messages    map[string]msgDeltaTrack
	thoughts    map[string]thoughtDeltaTrack
}

type msgDeltaTrack struct {
	seq              uint64
	lastSeq          uint64
	role             protocol.MessageRole
	contentLen       int
	contentHash      uint64
	streaming        bool
	steered          bool
	stop             string
	attachN          int
	annoN            int
	clientMsgID      string
	streamingContent string
}

type thoughtDeltaTrack struct {
	seq         uint64
	lastSeq     uint64
	contentLen  int
	contentHash uint64
	completed   bool
}

// finishMobileSnapshotDelta applies contract C2 to a mobile snapshot about to
// be serialized. partial == false rebuilds the tracker from the full timelines.
// partial == true rewrites each included timeline to message/thought deltas when
// the client is known to hold the previously sent revision; otherwise that
// session is left intact (full messages and thoughts) and its tracker is rebuilt.
func (b *Bridge) finishMobileSnapshotDelta(snap *client.StateSnapshot, partial bool, known, current map[string]uint64) {
	if b == nil || snap == nil {
		return
	}
	b.snapDeltaMu.Lock()
	defer b.snapDeltaMu.Unlock()
	if b.deltaTracker == nil {
		b.deltaTracker = make(map[string]*sessionDeltaTrack)
	}
	if !partial {
		next := make(map[string]*sessionDeltaTrack, len(snap.Timelines))
		for sid, tl := range snap.Timelines {
			if tl == nil {
				continue
			}
			next[sid] = trackTimeline(tl, revOf(current, sid))
		}
		b.deltaTracker = next
		return
	}
	if current != nil {
		for sid := range b.deltaTracker {
			if _, alive := current[sid]; !alive {
				delete(b.deltaTracker, sid)
			}
		}
	}
	for sid, tl := range snap.Timelines {
		if tl == nil {
			continue
		}
		curRev := revOf(current, sid)
		prev := b.deltaTracker[sid]
		knownRev := uint64(0)
		if known != nil {
			knownRev = known[sid]
		}
		if prev == nil || knownRev == 0 || knownRev != prev.lastSentRev || !deltaIdentityStable(prev, tl) {
			b.deltaTracker[sid] = trackTimeline(tl, curRev)
			continue
		}
		msgs, appends, thoughts := buildTimelineDelta(prev, tl)
		// Tracker must observe the full timeline, not the reduced slices we send.
		b.deltaTracker[sid] = trackTimeline(tl, curRev)
		if msgs == nil {
			msgs = []client.TimelineMessage{}
		}
		if thoughts == nil {
			thoughts = []client.ThoughtBlock{}
		}
		tl.Messages = msgs
		tl.Thoughts = thoughts
		tl.MessagesDeltaOnly = true
		tl.ThoughtsDeltaOnly = true
		if len(appends) > 0 {
			tl.ContentAppends = appends
		} else {
			tl.ContentAppends = nil
		}
	}
}

// pruneEvictedDeltaTrackers drops delta tracker entries for sessions whose timelines
// were evicted or marked incomplete (e.g., after TrimMobileMemory), avoiding stale
// streaming/hash state and ensuring subsequent SnapshotDeltaJSON calls stay consistent.
func (b *Bridge) pruneEvictedDeltaTrackers() {
	if b == nil || b.pool == nil {
		return
	}
	b.snapDeltaMu.Lock()
	if len(b.deltaTracker) == 0 {
		b.snapDeltaMu.Unlock()
		return
	}
	tracked := make([]string, 0, len(b.deltaTracker))
	for sid := range b.deltaTracker {
		tracked = append(tracked, sid)
	}
	b.snapDeltaMu.Unlock()

	drop := b.pool.FilterEvictedOrIncompleteSessions(tracked)
	if len(drop) == 0 {
		return
	}
	b.snapDeltaMu.Lock()
	for _, sid := range drop {
		delete(b.deltaTracker, sid)
	}
	b.snapDeltaMu.Unlock()
}

func revOf(revs map[string]uint64, sid string) uint64 {
	if revs == nil {
		return 0
	}
	return revs[sid]
}

func trackTimeline(tl *client.SessionTimeline, rev uint64) *sessionDeltaTrack {
	tr := &sessionDeltaTrack{
		lastSentRev: rev,
		messages:    make(map[string]msgDeltaTrack, len(tl.Messages)),
		thoughts:    make(map[string]thoughtDeltaTrack, len(tl.Thoughts)),
	}
	for _, m := range tl.Messages {
		if m.ID == "" {
			continue
		}
		tr.messages[m.ID] = trackMessage(m)
	}
	for _, th := range tl.Thoughts {
		if th.ThoughtID == "" {
			continue
		}
		tr.thoughts[th.ThoughtID] = trackThought(th)
	}
	return tr
}

func trackMessage(m client.TimelineMessage) msgDeltaTrack {
	tr := msgDeltaTrack{
		seq:         m.Seq,
		lastSeq:     m.LastSeq,
		role:        m.Role,
		contentLen:  len(m.Content),
		contentHash: hashText(m.Content),
		streaming:   m.Streaming,
		steered:     m.Steered,
		stop:        m.StopReason,
		attachN:     len(m.Attachments),
		annoN:       len(m.Annotations),
		clientMsgID: m.ClientMsgID,
	}
	if m.Streaming {
		tr.streamingContent = m.Content
	}
	return tr
}

func trackThought(th client.ThoughtBlock) thoughtDeltaTrack {
	return thoughtDeltaTrack{
		seq:         th.Seq,
		lastSeq:     th.LastSeq,
		contentLen:  len(th.Content),
		contentHash: hashText(th.Content),
		completed:   th.Completed,
	}
}

func deltaIdentityStable(prev *sessionDeltaTrack, tl *client.SessionTimeline) bool {
	seenMsg := make(map[string]struct{}, len(tl.Messages))
	for _, m := range tl.Messages {
		if m.ID == "" {
			return false
		}
		seenMsg[m.ID] = struct{}{}
	}
	for id := range prev.messages {
		if _, ok := seenMsg[id]; !ok {
			return false
		}
	}
	seenTh := make(map[string]struct{}, len(tl.Thoughts))
	for _, th := range tl.Thoughts {
		if th.ThoughtID == "" {
			return false
		}
		seenTh[th.ThoughtID] = struct{}{}
	}
	for id := range prev.thoughts {
		if _, ok := seenTh[id]; !ok {
			return false
		}
	}
	return true
}

func buildTimelineDelta(prev *sessionDeltaTrack, tl *client.SessionTimeline) (msgs []client.TimelineMessage, appends map[string]string, thoughts []client.ThoughtBlock) {
	for _, m := range tl.Messages {
		old, ok := prev.messages[m.ID]
		if !ok {
			msgs = append(msgs, m)
			continue
		}
		if suffix, ok := streamingAppend(old, m); ok {
			if appends == nil {
				appends = make(map[string]string)
			}
			appends[m.ID] = suffix
			continue
		}
		if messageTrackSame(old, m) {
			continue
		}
		msgs = append(msgs, m)
	}
	for _, th := range tl.Thoughts {
		old, ok := prev.thoughts[th.ThoughtID]
		if !ok || !thoughtTrackSame(old, th) {
			thoughts = append(thoughts, th)
		}
	}
	return msgs, appends, thoughts
}

func streamingAppend(old msgDeltaTrack, m client.TimelineMessage) (string, bool) {
	if !m.Streaming || !old.streaming || old.streamingContent == "" {
		return "", false
	}
	if m.Role != old.role || len(m.Attachments) != old.attachN || len(m.Annotations) != old.annoN {
		return "", false
	}
	if m.Steered != old.steered || m.StopReason != old.stop || m.ClientMsgID != old.clientMsgID {
		return "", false
	}
	if !strings.HasPrefix(m.Content, old.streamingContent) || len(m.Content) <= len(old.streamingContent) {
		return "", false
	}
	return m.Content[len(old.streamingContent):], true
}

func messageTrackSame(old msgDeltaTrack, m client.TimelineMessage) bool {
	return old.seq == m.Seq &&
		old.lastSeq == m.LastSeq &&
		old.role == m.Role &&
		old.contentLen == len(m.Content) &&
		old.contentHash == hashText(m.Content) &&
		old.streaming == m.Streaming &&
		old.steered == m.Steered &&
		old.stop == m.StopReason &&
		old.attachN == len(m.Attachments) &&
		old.annoN == len(m.Annotations) &&
		old.clientMsgID == m.ClientMsgID
}

func thoughtTrackSame(old thoughtDeltaTrack, th client.ThoughtBlock) bool {
	return old.seq == th.Seq &&
		old.lastSeq == th.LastSeq &&
		old.contentLen == len(th.Content) &&
		old.contentHash == hashText(th.Content) &&
		old.completed == th.Completed
}

func hashText(s string) uint64 {
	if s == "" {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

package node

import (
	"slices"
	"sync"

	"github.com/nwverse/persona/server/internal/transcript"
)

// bgMatcher finds whether a line holds any of scanBackground's markers in one pass over it: an Aho-Corasick automaton
// turned into a table, one lookup per byte. Testing each marker in turn (containsAny) read every line 28 times, and on a
// node's first list, which scans each listed transcript whole, that was most of the CPU it spent (docs/lessons/agents.md).
type bgMatcher struct {
	class  [256]int32
	stride int32
	next   []int32
	hit    []uint8
	always uint8
	all    uint8
}

const bgMatched = -1

// newBGMatcher builds a compact single-group matcher whose match stops on the first hit.
func newBGMatcher(markers [][]byte) *bgMatcher {
	return buildBGMatcher([][][]byte{markers}, false)
}

// newBGGroups builds a multi-group matcher (up to 8 groups) whose mask reports every matched group bit in one pass.
func newBGGroups(groups ...[][]byte) *bgMatcher {
	return buildBGMatcher(groups, true)
}

func buildBGMatcher(groups [][][]byte, masked bool) *bgMatcher {
	m := &bgMatcher{}
	classes := int32(1)
	for g, markers := range groups {
		if g >= 8 {
			break
		}
		bit := uint8(1) << g
		m.all |= bit
		for _, k := range markers {
			if len(k) == 0 {
				m.always |= bit
			}
			for _, c := range k {
				if m.class[c] == 0 {
					m.class[c] = classes
					classes++
				}
			}
		}
	}
	m.stride = classes
	goto_ := [][]int32{make([]int32, classes)}
	end := []uint8{0}
	for g, markers := range groups {
		if g >= 8 {
			break
		}
		bit := uint8(1) << g
		for _, k := range markers {
			s := int32(0)
			for _, c := range k {
				cls := m.class[c]
				if goto_[s][cls] == 0 {
					goto_ = append(goto_, make([]int32, classes))
					end = append(end, 0)
					goto_[s][cls] = int32(len(goto_) - 1)
				}
				s = goto_[s][cls]
			}
			end[s] |= bit
		}
	}
	delta := make([][]int32, len(goto_))
	fail := make([]int32, len(goto_))
	delta[0] = slices.Clone(goto_[0])
	queue := make([]int32, 0, len(goto_))
	for _, t := range goto_[0] {
		if t != 0 {
			queue = append(queue, t)
		}
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		end[s] |= end[fail[s]]
		delta[s] = make([]int32, classes)
		for c, t := range goto_[s] {
			if t != 0 {
				fail[t] = delta[fail[s]][c]
				delta[s][c] = t
				queue = append(queue, t)
			} else {
				delta[s][c] = delta[fail[s]][c]
			}
		}
	}
	m.next = make([]int32, len(delta)*int(classes))
	if masked {
		m.hit = end
		for s, row := range delta {
			base := s * int(classes)
			for c, t := range row {
				m.next[base+c] = t
			}
		}
		return m
	}
	for s, row := range delta {
		base := s * int(classes)
		for c, t := range row {
			if end[t] != 0 {
				m.next[base+c] = bgMatched
			} else {
				m.next[base+c] = t * classes
			}
		}
	}
	return m
}

// match reports whether line contains any marker from a newBGMatcher matcher.
func (m *bgMatcher) match(line []byte) bool {
	if m.always != 0 {
		return true
	}
	if m.hit != nil {
		return m.mask(line) != 0
	}
	next, class := m.next, &m.class
	s := int32(0)
	for _, c := range line {
		s = next[s+class[c]]
		if s < 0 {
			return true
		}
	}
	return false
}

// mask returns the bitmask of groups matched in line for a newBGGroups matcher.
func (m *bgMatcher) mask(line []byte) uint8 {
	got := m.always
	if got == m.all {
		return got
	}
	next, class, hit, stride, all := m.next, &m.class, m.hit, m.stride, m.all
	s := int32(0)
	for _, c := range line {
		s = next[s*stride+class[c]]
		if h := hit[s]; h != 0 {
			got |= h
			if got == all {
				return got
			}
		}
	}
	return got
}

// bgMatch is the matcher for the static markers, built on the first scan, not at start: the same binary runs as
// `personad hook` on each Claude Code event (docs/lessons/agents.md, "Package-level work").
var bgMatch = sync.OnceValue(func() *bgMatcher {
	return newBGMatcher(slices.Concat(bgMarkers, transcript.GoalMarkers, transcript.UltracodeMarkers, transcript.PlanMarkers))
})

const (
	bgMetaRefusal uint8 = 1 << iota
	bgMetaNaming
	bgMetaSpeed
)

// bgMetaMatch groups refusal, naming, and speed markers into one byte-class table so scanBackground
// scans non-matching lines once instead of running 13 separate bytes.Contains passes.
var bgMetaMatch = sync.OnceValue(func() *bgMatcher {
	return newBGGroups([][]byte{[]byte("model_refusal_")}, [][]byte{
		[]byte(`"custom-title"`), []byte(`"ai-title"`), []byte(`"usage"`), []byte(`"turn_context"`),
		[]byte(`"compact_boundary"`), []byte(`"compacted"`), []byte(`"context_compacted"`),
		[]byte(`"token_count"`), []byte(`"thread_settings_applied"`),
	}, [][]byte{[]byte(`"service_tier"`), []byte("Fast mode "), []byte(`"speed"`)})
})

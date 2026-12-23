package risk

import (
	"slices"
	"strings"
)

// ChangeState describes how a capability changed between two profiles
// (docs/design-v4.md section 1.2).
type ChangeState string

const (
	StateAppeared    ChangeState = "appeared"
	StateDisappeared ChangeState = "disappeared"
	StateChanged     ChangeState = "changed"
	StateKept        ChangeState = "kept"
)

// CapabilityChange summarizes the diff for one Capability across two profiles.
// StateKept with empty New, Removed, and Changed means no change was detected
// for that capability.
type CapabilityChange struct {
	Capability Capability
	State      ChangeState
	New        []Item
	Removed    []Item
	Changed    []Item
	Kept       []Item
}

// Comparison holds the full comparison between two profiles: active
// capability changes, mention-only items kept out of appeared/disappeared, and
// files whose analyzability changed.
type Comparison struct {
	Changes           []CapabilityChange
	Mentions          []Item
	UnanalyzedAdded   []string
	UnanalyzedRemoved []string
	UnanalyzedKept    []string
}

// Compare returns the active capability changes between before and after in a
// fixed, input-independent order. Use CompareProfiles when mentions or
// unanalyzable-file transitions are also needed.
func Compare(before, after Profile) []CapabilityChange {
	return CompareProfiles(before, after).Changes
}

// CompareProfiles compares two profiles without mutating either input.
// Mentions never produce appeared or disappeared entries; they are returned
// separately in Mentions. Files that became unanalyzable are reported in
// UnanalyzedAdded, and before-only items whose evidence touches any path in
// after.Unanalyzed are never reported as disappeared.
func CompareProfiles(before, after Profile) Comparison {
	unAdded, unRemoved, unKept, afterUnSet := compareUnanalyzed(before.Unanalyzed, after.Unanalyzed)

	beforeActive, _ := partitionItems(before.Items)
	afterActive, afterMentions := partitionItems(after.Items)

	caps := collectCapabilities(beforeActive, afterActive)
	changes := make([]CapabilityChange, 0, len(caps))
	for _, cap := range caps {
		var change CapabilityChange
		if isFileSHAWeighted(cap) {
			change = compareFileItems(cap, beforeActive[cap], afterActive[cap], afterUnSet)
		} else {
			change = compareKeyedItems(cap, beforeActive[cap], afterActive[cap], afterUnSet)
		}
		if len(change.New) == 0 && len(change.Removed) == 0 && len(change.Changed) == 0 && len(change.Kept) == 0 {
			continue
		}
		changes = append(changes, change)
	}

	slices.SortFunc(afterMentions, compareItems)
	return Comparison{
		Changes:           changes,
		Mentions:          afterMentions,
		UnanalyzedAdded:   unAdded,
		UnanalyzedRemoved: unRemoved,
		UnanalyzedKept:    unKept,
	}
}

func isFileSHAWeighted(cap Capability) bool {
	return cap == CapScripts || cap == CapExecutables
}

func compareUnanalyzed(before, after []string) (added, removed, kept []string, afterSet map[string]struct{}) {
	bSet := make(map[string]struct{}, len(before))
	for _, p := range before {
		if cp := cleanSkillPath(p); cp != "" {
			bSet[cp] = struct{}{}
		}
	}
	afterSet = make(map[string]struct{}, len(after))
	for _, p := range after {
		if cp := cleanSkillPath(p); cp != "" {
			afterSet[cp] = struct{}{}
		}
	}
	for p := range afterSet {
		if _, ok := bSet[p]; ok {
			kept = append(kept, p)
		} else {
			added = append(added, p)
		}
	}
	for p := range bSet {
		if _, ok := afterSet[p]; !ok {
			removed = append(removed, p)
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	slices.Sort(kept)
	return added, removed, kept, afterSet
}

func partitionItems(items []Item) (active map[Capability]map[string]Item, mentions []Item) {
	type merged struct {
		item   Item
		hasUse bool
	}
	byKey := make(map[itemKey]*merged, len(items))
	for _, it := range items {
		if it.Target == "" {
			continue
		}
		key := itemKey{cap: it.Capability, target: it.Target}
		m, ok := byKey[key]
		if !ok {
			cloned := cloneItem(it)
			byKey[key] = &merged{item: cloned, hasUse: !it.Mention}
			continue
		}
		if it.SHA != "" && m.item.SHA == "" {
			m.item.SHA = it.SHA
		}
		switch {
		case !it.Mention && !m.hasUse:
			m.hasUse = true
			m.item.Mention = false
			m.item.Evidence = cloneEvidences(it.Evidence)
		case !it.Mention && m.hasUse, it.Mention && !m.hasUse:
			for _, ev := range it.Evidence {
				m.item.Evidence = appendEvidenceBounded(m.item.Evidence, ev)
			}
			sortEvidences(m.item.Evidence)
		}
	}

	active = make(map[Capability]map[string]Item)
	for k, m := range byKey {
		if !m.hasUse {
			mentions = append(mentions, m.item)
			continue
		}
		sub, ok := active[k.cap]
		if !ok {
			sub = make(map[string]Item)
			active[k.cap] = sub
		}
		sub[k.target] = m.item
	}
	return active, mentions
}

func cloneItem(it Item) Item {
	return Item{
		Capability: it.Capability,
		Target:     it.Target,
		Mention:    it.Mention,
		SHA:        it.SHA,
		Evidence:   cloneEvidences(it.Evidence),
	}
}

func cloneEvidences(ev []Evidence) []Evidence {
	if len(ev) == 0 {
		return nil
	}
	out := slices.Clone(ev)
	sortEvidences(out)
	return out
}

func collectCapabilities(before, after map[Capability]map[string]Item) []Capability {
	seen := make(map[Capability]struct{}, len(before)+len(after))
	for c := range before {
		seen[c] = struct{}{}
	}
	for c := range after {
		seen[c] = struct{}{}
	}
	out := make([]Capability, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Capability) int {
		if ra, rb := capOrder(a), capOrder(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(string(a), string(b))
	})
	return out
}

func compareKeyedItems(cap Capability, before, after map[string]Item, afterUnanalyzed map[string]struct{}) CapabilityChange {
	var ch CapabilityChange
	ch.Capability = cap

	for target, a := range after {
		if _, ok := before[target]; ok {
			ch.Kept = append(ch.Kept, a)
		} else {
			ch.New = append(ch.New, a)
		}
	}
	for target, b := range before {
		if _, ok := after[target]; ok {
			continue
		}
		// Never claim an item disappeared when its source could not be analyzed in after.
		if anyEvidenceIn(b.Evidence, afterUnanalyzed) {
			continue
		}
		ch.Removed = append(ch.Removed, b)
	}
	finalizeChange(&ch)
	return ch
}

func compareFileItems(cap Capability, before, after map[string]Item, afterUnanalyzed map[string]struct{}) CapabilityChange {
	var ch CapabilityChange
	ch.Capability = cap

	var unmatchedBefore, unmatchedAfter []Item
	for target, a := range after {
		if b, ok := before[target]; ok {
			if b.SHA != a.SHA {
				ch.Changed = append(ch.Changed, a)
			} else {
				ch.Kept = append(ch.Kept, a)
			}
		} else {
			unmatchedAfter = append(unmatchedAfter, a)
		}
	}
	for target, b := range before {
		if _, ok := after[target]; !ok {
			unmatchedBefore = append(unmatchedBefore, b)
		}
	}

	slices.SortFunc(unmatchedBefore, compareItems)
	slices.SortFunc(unmatchedAfter, compareItems)

	// Match moved files 1-to-1 by non-empty SHA in deterministic path order.
	beforeBySHA := make(map[string][]int)
	for i, b := range unmatchedBefore {
		if b.SHA != "" {
			beforeBySHA[b.SHA] = append(beforeBySHA[b.SHA], i)
		}
	}
	usedBefore := make([]bool, len(unmatchedBefore))
	for _, a := range unmatchedAfter {
		if a.SHA != "" && len(beforeBySHA[a.SHA]) > 0 {
			idx := beforeBySHA[a.SHA][0]
			beforeBySHA[a.SHA] = beforeBySHA[a.SHA][1:]
			usedBefore[idx] = true
			ch.Kept = append(ch.Kept, a)
			continue
		}
		ch.New = append(ch.New, a)
	}
	for i, b := range unmatchedBefore {
		if usedBefore[i] {
			continue
		}
		if anyEvidenceIn(b.Evidence, afterUnanalyzed) {
			continue
		}
		ch.Removed = append(ch.Removed, b)
	}

	finalizeChange(&ch)
	return ch
}

func anyEvidenceIn(ev []Evidence, paths map[string]struct{}) bool {
	if len(paths) == 0 {
		return false
	}
	for _, e := range ev {
		if _, ok := paths[cleanSkillPath(e.Path)]; ok {
			return true
		}
	}
	return false
}

func finalizeChange(ch *CapabilityChange) {
	slices.SortFunc(ch.New, compareItems)
	slices.SortFunc(ch.Removed, compareItems)
	slices.SortFunc(ch.Changed, compareItems)
	slices.SortFunc(ch.Kept, compareItems)

	switch {
	case len(ch.Kept) == 0 && len(ch.Changed) == 0 && len(ch.Removed) == 0 && len(ch.New) > 0:
		ch.State = StateAppeared
	case len(ch.Kept) == 0 && len(ch.Changed) == 0 && len(ch.New) == 0 && len(ch.Removed) > 0:
		ch.State = StateDisappeared
	case len(ch.Changed) > 0:
		ch.State = StateChanged
	default:
		ch.State = StateKept
	}
}

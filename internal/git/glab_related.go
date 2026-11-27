package git

import (
	"regexp"
	"sort"
	"strings"
)

// Relation says why an MR is listed for a workspace repo. An MR can carry
// several.
type Relation uint8

const (
	// RelBranch: the MR's source branch is the workspace branch.
	RelBranch Relation = 1 << iota
	// RelName: the source branch starts with the workspace's ticket key.
	RelName
	// RelStacked: the MR targets the source branch of another listed MR.
	RelStacked
	// RelStackBase: another listed MR targets this MR's source branch.
	RelStackBase
	// RelPinned: the user pinned the MR to the workspace repo.
	RelPinned
)

// maxStackDepth caps the stack walk. Each step follows one hop in both
// directions, and a step may cost a glab call, so a cycle or a long chain
// of colleagues' MRs must not run on.
const maxStackDepth = 10

// ticketNamePattern is a workspace name that is exactly a ticket key. Free
// names such as "profit-rules-CRUD" get no name matching.
var ticketNamePattern = regexp.MustCompile(`^[A-Z][A-Z0-9]+-\d+$`)

// TicketKeyOf returns name when it is a ticket key ("PE-41406"), else "".
func TicketKeyOf(name string) string {
	if ticketNamePattern.MatchString(name) {
		return name
	}
	return ""
}

// matchesTicket reports whether a branch belongs to the ticket: the key
// followed by "-" or "_", so PE-4140 never claims PE-41406.
func matchesTicket(branch, key string) bool {
	rest, ok := strings.CutPrefix(branch, key)
	return ok && rest != "" && (rest[0] == '-' || rest[0] == '_')
}

// MRSource answers the lookups the rules need for one repo. Authored is the
// user's open MRs; the lookups are the extra glab calls.
type MRSource interface {
	Authored() []MergeRequest
	BySourceBranch(branch string) ([]MergeRequest, error)
	ByIID(iid int) (*MergeRequest, error)
}

// RelatedQuery is one workspace repo's input to the rules. FallbackLookup
// allows the `--source-branch` lookup for a branch with no authored MR; it is
// off for a branch that was never pushed.
type RelatedQuery struct {
	Branch         string
	TicketKey      string
	DefaultBranch  string
	Pins           []int
	FallbackLookup bool
}

// RelatedMR is one MR of a workspace repo and why it is listed. Err is set
// when its lookup (a pin, or its stack base) failed.
type RelatedMR struct {
	MR          MergeRequest
	Relations   Relation
	BaseMissing bool
	Err         error
}

// CollectRelated applies the four rules — branch, ticket name, stack
// closure, pins — and returns the MRs in display order. The error is the
// branch lookup's: without it the repo's status is unknown.
func CollectRelated(q RelatedQuery, src MRSource) ([]RelatedMR, error) {
	c := &collector{q: q, src: src, byIID: map[int]*RelatedMR{}}
	if err := c.addBranch(); err != nil {
		return nil, err
	}
	c.addNameMatches()
	c.addPins()
	c.closeStack()
	return c.ordered(), nil
}

type collector struct {
	q     RelatedQuery
	src   MRSource
	byIID map[int]*RelatedMR
	order []int
}

// add lists mr with rel, or adds rel to it when already listed. It reports
// whether mr is new.
func (c *collector) add(mr MergeRequest, rel Relation) bool {
	if existing, ok := c.byIID[mr.IID]; ok {
		existing.Relations |= rel
		return false
	}
	c.byIID[mr.IID] = &RelatedMR{MR: mr, Relations: rel}
	c.order = append(c.order, mr.IID)
	return true
}

func (c *collector) authoredWhere(match func(MergeRequest) bool) []MergeRequest {
	var out []MergeRequest
	for _, mr := range c.src.Authored() {
		if match(mr) {
			out = append(out, mr)
		}
	}
	return out
}

// addBranch is rule 1. Someone else may have opened the MR from the user's
// branch, so a miss in the authored list falls back to a branch lookup.
func (c *collector) addBranch() error {
	mrs := c.authoredWhere(func(mr MergeRequest) bool { return mr.SourceBranch == c.q.Branch })
	if len(mrs) == 0 && c.q.FallbackLookup && c.q.Branch != "" {
		var err error
		if mrs, err = c.src.BySourceBranch(c.q.Branch); err != nil {
			return err
		}
	}
	for _, mr := range mrs {
		c.add(mr, RelBranch)
	}
	return nil
}

// addNameMatches is rule 2, for ticket-named workspaces only.
func (c *collector) addNameMatches() {
	if c.q.TicketKey == "" {
		return
	}
	for _, mr := range c.authoredWhere(func(mr MergeRequest) bool { return matchesTicket(mr.SourceBranch, c.q.TicketKey) }) {
		c.add(mr, RelName)
	}
}

// addPins is rule 4. A pin missing from the authored list is looked up by
// iid, which also finds it merged or closed.
func (c *collector) addPins() {
	for _, iid := range c.q.Pins {
		if found := c.authoredWhere(func(mr MergeRequest) bool { return mr.IID == iid }); len(found) > 0 {
			c.add(found[0], RelPinned)
			continue
		}
		if _, listed := c.byIID[iid]; listed {
			c.add(MergeRequest{IID: iid}, RelPinned)
			continue
		}
		mr, err := c.src.ByIID(iid)
		if err != nil {
			c.add(MergeRequest{IID: iid}, RelPinned)
			c.byIID[iid].Err = err
			continue
		}
		c.add(*mr, RelPinned)
	}
}

// closeStack is rule 3: repeat until nothing is added, at most
// maxStackDepth steps.
func (c *collector) closeStack() {
	for range maxStackDepth {
		if !c.stackStep() {
			break
		}
	}
	c.tagStack()
}

// stackStep adds, for every listed open MR, the authored MRs targeting its
// source branch and the MR whose source branch is its target.
func (c *collector) stackStep() bool {
	added := false
	for _, iid := range append([]int(nil), c.order...) {
		r := c.byIID[iid]
		if !r.MR.Open() || r.Err != nil {
			continue
		}
		source := r.MR.SourceBranch
		for _, mr := range c.authoredWhere(func(mr MergeRequest) bool { return mr.TargetBranch == source && mr.SourceBranch != source }) {
			added = c.add(mr, 0) || added
		}
		added = c.addBase(r) || added
	}
	return added
}

// addBase finds the MR r is stacked on: authored first, else a colleague's
// via a branch lookup. None at all means the base was merged or deleted.
func (c *collector) addBase(r *RelatedMR) bool {
	target := r.MR.TargetBranch
	if target == "" || target == c.q.DefaultBranch || c.listedSource(target) {
		return false
	}
	bases := c.authoredWhere(func(mr MergeRequest) bool { return mr.SourceBranch == target })
	if len(bases) == 0 {
		var err error
		if bases, err = c.src.BySourceBranch(target); err != nil {
			r.Err = err
			return false
		}
	}
	if len(bases) == 0 {
		r.BaseMissing = true
		return false
	}
	return c.add(bases[0], 0)
}

func (c *collector) listedSource(branch string) bool {
	for _, r := range c.byIID {
		if r.MR.SourceBranch == branch && r.MR.Open() {
			return true
		}
	}
	return false
}

// tagStack labels every stacked pair, however each side was found.
func (c *collector) tagStack() {
	for _, upper := range c.byIID {
		for _, base := range c.byIID {
			if upper != base && upper.MR.Open() && base.MR.Open() && upper.MR.TargetBranch == base.MR.SourceBranch {
				upper.Relations |= RelStacked
				base.Relations |= RelStackBase
			}
		}
	}
}

// ordered is the display order: branch MR, then the stack base to top, then
// name matches, then pins; ties keep discovery order.
func (c *collector) ordered() []RelatedMR {
	out := make([]RelatedMR, 0, len(c.order))
	for _, iid := range c.order {
		out = append(out, *c.byIID[iid])
	}
	sort.SliceStable(out, func(i, j int) bool {
		gi, gj := displayGroup(out[i]), displayGroup(out[j])
		if gi != gj {
			return gi < gj
		}
		return c.stackDepth(out[i]) < c.stackDepth(out[j])
	})
	return out
}

func displayGroup(r RelatedMR) int {
	switch {
	case r.Relations&RelBranch != 0:
		return 0
	case r.Relations&(RelStacked|RelStackBase) != 0 || r.BaseMissing:
		return 1
	case r.Relations&RelName != 0:
		return 2
	}
	return 3
}

// stackDepth counts listed MRs below r, so a stack sorts base first.
func (c *collector) stackDepth(r RelatedMR) int {
	depth, target := 0, r.MR.TargetBranch
	for depth < maxStackDepth {
		base := c.openBySource(target)
		if base == nil {
			break
		}
		depth, target = depth+1, base.MR.TargetBranch
	}
	return depth
}

func (c *collector) openBySource(branch string) *RelatedMR {
	for _, iid := range c.order {
		if r := c.byIID[iid]; r.MR.SourceBranch == branch && r.MR.Open() {
			return r
		}
	}
	return nil
}

// Labels names r's relations for display, e.g. "branch · stacked on PE-1".
func (rc RepoChecks) Labels() []string {
	var labels []string
	add := func(rel Relation, text string) {
		if rc.Relations&rel != 0 {
			labels = append(labels, text)
		}
	}
	add(RelBranch, "branch")
	add(RelName, "name")
	if rc.MR != nil && (rc.Relations&RelStacked != 0 || rc.BaseMissing) {
		labels = append(labels, "stacked on "+rc.MR.TargetBranch)
	}
	add(RelStackBase, "stack base")
	add(RelPinned, "pinned")
	if rc.BaseMissing {
		labels = append(labels, "base has no open MR — merged or deleted? retarget")
	}
	return labels
}

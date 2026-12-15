package git

import (
	"regexp"
	"slices"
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
	// RelCheckout: the source branch is checked out in a worktree inside the
	// workspace directory, other than the workspace branch.
	RelCheckout
)

// CheckedOutLabel marks the MR of the branch the workspace's own worktree
// has checked out instead of the workspace branch.
const CheckedOutLabel = "checked out"

// worktreeLabelPrefix leads the label of an MR whose branch is checked out
// in an extra worktree, followed by that worktree's directory name.
const worktreeLabelPrefix = "worktree "

// WorktreeLabel is the label for a branch checked out in the extra worktree
// dir, e.g. "worktree baseimages-fixes".
func WorktreeLabel(dir string) string { return worktreeLabelPrefix + dir }

// maxStackDepth caps the stack walk. Each step follows one hop in both
// directions, and a step may cost a glab call, so a cycle or a long chain
// of colleagues' MRs must not run on.
const maxStackDepth = 10

// ticketNamePattern is a workspace name that leads with a ticket key: the key
// alone ("PE-41406") or followed by "-" or "_" and anything (the lobby's
// "PE-41406-fix-rounding"). The digits are greedy and must end at the
// separator, so "PE-4140" is never read out of "PE-41406". Free names such as
// "profit-rules-CRUD" get no name matching.
var ticketNamePattern = regexp.MustCompile(`^([A-Z][A-Z0-9]+-\d+)(?:[-_].*)?$`)

// TicketKeyOf returns the ticket key a workspace name leads with ("PE-41406"
// for "PE-41406" or "PE-41406-fix-rounding"), else "".
func TicketKeyOf(name string) string {
	if m := ticketNamePattern.FindStringSubmatch(name); m != nil {
		return m[1]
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
	Checkouts      []Checkout
}

// Checkout is a branch checked out inside the workspace directory other than
// the workspace branch (rule 5). Label is shown on its MR; FallbackLookup
// follows the same pushed-branch rule as RelatedQuery's.
type Checkout struct {
	Branch         string
	Label          string
	FallbackLookup bool
}

// RelatedMR is one MR of a workspace repo and why it is listed. Err is set
// when its lookup (a pin, or its stack base) failed. Checkouts holds the
// rule-5 labels.
type RelatedMR struct {
	MR          MergeRequest
	Relations   Relation
	Checkouts   []string
	BaseMissing bool
	Err         error
}

// CollectRelated applies the five rules — branch, ticket name, stack
// closure, pins, worktree checkouts — and returns the MRs in display order.
// The error is a branch lookup's: without it the repo's status is unknown.
func CollectRelated(q RelatedQuery, src MRSource) ([]RelatedMR, error) {
	c := &collector{q: q, src: src, byIID: map[int]*RelatedMR{}}
	if err := c.addBranch(); err != nil {
		return nil, err
	}
	if err := c.addCheckouts(); err != nil {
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

// branchMRs finds the open MRs from branch. Someone else may have opened
// one, so a miss in the authored list falls back to a branch lookup when
// fallback allows it.
func (c *collector) branchMRs(branch string, fallback bool) ([]MergeRequest, error) {
	mrs := c.authoredWhere(func(mr MergeRequest) bool { return mr.SourceBranch == branch })
	if len(mrs) > 0 || !fallback || branch == "" {
		return mrs, nil
	}
	return c.src.BySourceBranch(branch)
}

// addBranch is rule 1.
func (c *collector) addBranch() error {
	mrs, err := c.branchMRs(c.q.Branch, c.q.FallbackLookup)
	if err != nil {
		return err
	}
	for _, mr := range mrs {
		c.add(mr, RelBranch)
	}
	return nil
}

// addCheckouts is rule 5: branches checked out inside the workspace
// directory. Their MRs then seed the stack closure like any listed MR.
func (c *collector) addCheckouts() error {
	for _, co := range c.q.Checkouts {
		mrs, err := c.branchMRs(co.Branch, co.FallbackLookup)
		if err != nil {
			return err
		}
		for _, mr := range mrs {
			c.add(mr, RelCheckout)
			r := c.byIID[mr.IID]
			if !slices.Contains(r.Checkouts, co.Label) {
				r.Checkouts = append(r.Checkouts, co.Label)
			}
		}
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
// worktree checkouts, then name matches, then pins; ties keep discovery
// order.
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
	case r.Relations&RelCheckout != 0:
		return 2
	case r.Relations&RelName != 0:
		return 3
	}
	return 4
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
	labels = append(labels, rc.Checkouts...)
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

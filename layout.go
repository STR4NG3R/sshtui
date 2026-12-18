package main

// Split directions follow tmux naming:
//
//	DirH ("%")  divides the area into left | right
//	DirV ("\"") divides the area into top / bottom
type Dir int

const (
	DirNone Dir = iota
	DirH
	DirV
)

type Rect struct{ X, Y, W, H int }

type Node struct {
	Dir    Dir
	Ratio  float64
	A, B   *Node
	Parent *Node
	Pane   *Pane // set only on leaves
	Rect   Rect
}

func newLeaf(p *Pane) *Node { return &Node{Pane: p} }

func (n *Node) IsLeaf() bool { return n.Dir == DirNone }

// Leaves returns the leaves in depth-first (left/top first) order.
func (n *Node) Leaves() []*Node {
	if n.IsLeaf() {
		return []*Node{n}
	}
	return append(n.A.Leaves(), n.B.Leaves()...)
}

func (n *Node) First() *Node {
	for !n.IsLeaf() {
		n = n.A
	}
	return n
}

// Split turns leaf into a container holding its old pane and np. It returns
// the new leaf (holding np).
func (n *Node) Split(dir Dir, np *Pane) *Node {
	a := &Node{Pane: n.Pane, Parent: n}
	b := &Node{Pane: np, Parent: n}
	n.Pane = nil
	n.Dir = dir
	n.Ratio = 0.5
	n.A, n.B = a, b
	return b
}

// Remove deletes leaf from the tree. It returns the node that should receive
// focus, or nil if the tree is now empty (leaf was the root).
func (n *Node) Remove() *Node {
	p := n.Parent
	if p == nil {
		return nil
	}
	sib := p.A
	if sib == n {
		sib = p.B
	}
	p.Dir, p.Ratio, p.A, p.B, p.Pane = sib.Dir, sib.Ratio, sib.A, sib.B, sib.Pane
	if p.A != nil {
		p.A.Parent, p.B.Parent = p, p
	}
	return p.First()
}

const (
	minPaneW = 3
	minPaneH = 2
)

// Layout assigns rectangles to every node inside r.
func (n *Node) Layout(r Rect) {
	n.Rect = r
	switch n.Dir {
	case DirH:
		avail := r.W - 1
		wa := clamp(int(float64(avail)*n.ratio()), minInt(minPaneW, avail), maxInt(avail-minPaneW, 0))
		n.A.Layout(Rect{r.X, r.Y, wa, r.H})
		n.B.Layout(Rect{r.X + wa + 1, r.Y, maxInt(avail-wa, 0), r.H})
	case DirV:
		ha := clamp(int(float64(r.H)*n.ratio()), minInt(minPaneH, r.H), maxInt(r.H-minPaneH, 0))
		n.A.Layout(Rect{r.X, r.Y, r.W, ha})
		n.B.Layout(Rect{r.X, r.Y + ha, r.W, r.H - ha})
	}
}

func (n *Node) ratio() float64 {
	if n.Ratio <= 0 || n.Ratio >= 1 {
		return 0.5
	}
	return n.Ratio
}

// CanSplit tells whether leaf has enough room to be divided in dir.
func (n *Node) CanSplit(dir Dir) bool {
	if dir == DirH {
		return n.Rect.W >= 2*minPaneW+1
	}
	return n.Rect.H >= 2*minPaneH
}

// Resize moves the divider of the closest ancestor split of kind dir by
// delta (positive = right/down). It reports whether something changed.
func (n *Node) Resize(dir Dir, delta float64) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Dir == dir {
			r := p.ratio() + delta
			if r < 0.1 {
				r = 0.1
			}
			if r > 0.9 {
				r = 0.9
			}
			p.Ratio = r
			return true
		}
	}
	return false
}

// Neighbor finds the closest leaf in a direction (dx,dy in {-1,0,1}).
func Neighbor(cur *Node, leaves []*Node, dx, dy int) *Node {
	cx, cy := cur.Rect.X*2+cur.Rect.W, cur.Rect.Y*2+cur.Rect.H // doubled centres
	var best *Node
	bestScore := 1 << 30
	for _, l := range leaves {
		if l == cur {
			continue
		}
		lx, ly := l.Rect.X*2+l.Rect.W, l.Rect.Y*2+l.Rect.H
		var along, across int
		switch {
		case dx < 0 && l.Rect.X+l.Rect.W <= cur.Rect.X:
			along, across = cx-lx, abs(cy-ly)
		case dx > 0 && l.Rect.X >= cur.Rect.X+cur.Rect.W:
			along, across = lx-cx, abs(cy-ly)
		case dy < 0 && l.Rect.Y+l.Rect.H <= cur.Rect.Y:
			along, across = cy-ly, abs(cx-lx)
		case dy > 0 && l.Rect.Y >= cur.Rect.Y+cur.Rect.H:
			along, across = ly-cy, abs(cx-lx)
		default:
			continue
		}
		if s := along + across*2; s < bestScore {
			best, bestScore = l, s
		}
	}
	return best
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

// ToSpec converts the tree to its persistent form (no passwords).
func (n *Node) ToSpec() *NodeSpec {
	if n.IsLeaf() {
		return &NodeSpec{HostID: n.Pane.HostID}
	}
	d := "h"
	if n.Dir == DirV {
		d = "v"
	}
	return &NodeSpec{Dir: d, Ratio: n.ratio(), A: n.A.ToSpec(), B: n.B.ToSpec()}
}

// BuildTree creates a tree from a spec. mk builds the pane for each leaf.
func BuildTree(s *NodeSpec, parent *Node, mk func(hostID string) *Pane) *Node {
	n := &Node{Parent: parent}
	if s == nil || s.Dir == "" || s.A == nil || s.B == nil {
		hid := ""
		if s != nil {
			hid = s.HostID
		}
		n.Pane = mk(hid)
		return n
	}
	n.Dir = DirH
	if s.Dir == "v" {
		n.Dir = DirV
	}
	n.Ratio = s.Ratio
	n.A = BuildTree(s.A, n, mk)
	n.B = BuildTree(s.B, n, mk)
	return n
}

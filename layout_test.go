package main

import "testing"

func TestSplitRemoveAndSpec(t *testing.T) {
	root := newLeaf(&Pane{HostID: "a"})
	b := root.Split(DirH, &Pane{HostID: "b"})
	c := b.Split(DirV, &Pane{HostID: "c"})
	root.Layout(Rect{0, 0, 81, 40})

	leaves := root.Leaves()
	if len(leaves) != 3 {
		t.Fatalf("want 3 leaves, got %d", len(leaves))
	}
	if leaves[0].Rect.W+leaves[1].Rect.W+1 != 81 {
		t.Fatalf("widths do not add up: %+v %+v", leaves[0].Rect, leaves[1].Rect)
	}
	if n := Neighbor(leaves[0], leaves, 1, 0); n == nil || n.Pane.HostID != "b" {
		t.Fatalf("right neighbour of a should be b, got %+v", n)
	}
	if n := Neighbor(leaves[1], leaves, 0, 1); n != c {
		t.Fatal("below b should be c")
	}

	spec := root.ToSpec()
	rebuilt := BuildTree(spec, nil, func(id string) *Pane { return &Pane{HostID: id} })
	var ids string
	for _, l := range rebuilt.Leaves() {
		ids += l.Pane.HostID
	}
	if ids != "abc" {
		t.Fatalf("rebuilt order = %q", ids)
	}

	focus := c.Remove()
	if focus == nil || focus.Pane.HostID != "b" || len(root.Leaves()) != 2 {
		t.Fatal("removing c should leave a|b with focus on b")
	}
	if leaves[0].Resize(DirH, 0.1); root.Ratio < 0.59 || root.Ratio > 0.61 {
		t.Fatalf("ratio = %v", root.Ratio)
	}
}

func TestScrollbackSetting(t *testing.T) {
	defer applyScrollback(0)
	for in, want := range map[int]int{0: defaultScrollback, 50: defaultScrollback, 2000: 2000, 200000: defaultScrollback} {
		applyScrollback(in)
		if scrollbackLines != want {
			t.Errorf("applyScrollback(%d) = %d, want %d", in, scrollbackLines, want)
		}
	}
	applyScrollback(300)
	p := &Pane{}
	p.Resize(20, 5)
	for i := 0; i < 1000; i++ {
		p.Print("x\n")
	}
	if n := p.MaxScroll(); n != 300 {
		t.Errorf("history = %d lines, want 300", n)
	}
	p.Destroy()
}

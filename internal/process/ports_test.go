package process

import (
	"testing"
)

func TestPortAllocator_AllocatePort(t *testing.T) {
	p := NewPortAllocator(6200, 10)

	// First allocation
	port1 := p.AllocatePort("/workspace1")
	if port1 != 6200 {
		t.Errorf("First allocation = %d, want 6200", port1)
	}

	// Second allocation
	port2 := p.AllocatePort("/workspace2")
	if port2 != 6210 {
		t.Errorf("Second allocation = %d, want 6210", port2)
	}

	// Same workspace should return same port
	port1Again := p.AllocatePort("/workspace1")
	if port1Again != port1 {
		t.Errorf("Same workspace returned different port: %d != %d", port1Again, port1)
	}
}

func TestPortAllocator_GetPort(t *testing.T) {
	p := NewPortAllocator(6200, 10)

	// Before allocation
	_, ok := p.GetPort("/workspace1")
	if ok {
		t.Error("GetPort should return false for unallocated workspace")
	}

	// After allocation
	p.AllocatePort("/workspace1")
	port, ok := p.GetPort("/workspace1")
	if !ok {
		t.Error("GetPort should return true for allocated workspace")
	}
	if port != 6200 {
		t.Errorf("GetPort = %d, want 6200", port)
	}
}

func TestPortAllocator_ReleasePort(t *testing.T) {
	p := NewPortAllocator(6200, 10)

	p.AllocatePort("/workspace1")
	p.ReleasePort("/workspace1")

	_, ok := p.GetPort("/workspace1")
	if ok {
		t.Error("GetPort should return false after release")
	}
}

func TestPortAllocator_PortRange(t *testing.T) {
	p := NewPortAllocator(6200, 10)

	port, rangeEnd := p.PortRange("/workspace1")
	if port != 6200 {
		t.Errorf("port = %d, want 6200", port)
	}
	if rangeEnd != 6209 {
		t.Errorf("rangeEnd = %d, want 6209", rangeEnd)
	}
}

func TestPortAllocator_ConcurrentAccess(t *testing.T) {
	p := NewPortAllocator(6200, 10)

	// Run concurrent allocations
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func(n int) {
			p.AllocatePort("/workspace" + string(rune('0'+n)))
			done <- true
		}(i)
	}

	// Wait for all goroutines
	for i := 0; i < 10; i++ {
		<-done
	}

	// Verify no crashes occurred (mutex protection)
}

func TestPortAllocator_SeedKeepsPersistedPorts(t *testing.T) {
	p := NewPortAllocator(6200, 10)
	if rejected := p.Seed([]PortSeed{{Root: "/a", Port: 6220}, {Root: "/b", Port: 6200}}); rejected != nil {
		t.Fatalf("Seed() rejected = %v, want none", rejected)
	}
	for root, want := range map[string]int{"/a": 6220, "/b": 6200} {
		if got := p.AllocatePort(root); got != want {
			t.Errorf("AllocatePort(%s) = %d, want %d", root, got, want)
		}
	}
}

func TestPortAllocator_AllocationSkipsSeededRanges(t *testing.T) {
	tests := []struct {
		name  string
		seeds []PortSeed
		want  int
	}{
		{name: "first slot taken", seeds: []PortSeed{{Root: "/a", Port: 6200}}, want: 6210},
		{name: "gap reused", seeds: []PortSeed{{Root: "/a", Port: 6210}}, want: 6200},
		{name: "off-grid seed blocks both slots it overlaps", seeds: []PortSeed{{Root: "/a", Port: 6205}}, want: 6220},
		{name: "consecutive taken", seeds: []PortSeed{{Root: "/a", Port: 6200}, {Root: "/b", Port: 6210}}, want: 6220},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewPortAllocator(6200, 10)
			p.Seed(tt.seeds)
			if got := p.AllocatePort("/new"); got != tt.want {
				t.Errorf("AllocatePort(/new) = %d, want %d", got, tt.want)
			}
		})
	}
}

// A restart builds a fresh allocator. Without seeding, whichever root asked
// first would get 6200; with the persisted ports seeded, each keeps its own
// even when another root is touched first.
func TestPortAllocator_StableAcrossRestart(t *testing.T) {
	before := NewPortAllocator(6200, 10)
	persisted := []PortSeed{
		{Root: "/a", Port: before.AllocatePort("/a")},
		{Root: "/b", Port: before.AllocatePort("/b")},
	}

	after := NewPortAllocator(6200, 10)
	after.AllocatePort("/early") // an agent launch racing the load takes 6200
	after.Seed(persisted)
	for _, s := range persisted {
		if got := after.AllocatePort(s.Root); got != s.Port {
			t.Errorf("after restart AllocatePort(%s) = %d, want persisted %d", s.Root, got, s.Port)
		}
	}
	if got := after.AllocatePort("/early"); got == persisted[0].Port || got == persisted[1].Port {
		t.Errorf("evicted root re-allocated onto a persisted port %d", got)
	}
}

func TestPortAllocator_SeedRejectsCollidingSeed(t *testing.T) {
	p := NewPortAllocator(6200, 10)
	rejected := p.Seed([]PortSeed{{Root: "/a", Port: 6200}, {Root: "/b", Port: 6200}})
	if len(rejected) != 1 || rejected[0] != "/b" {
		t.Fatalf("Seed() rejected = %v, want [/b]", rejected)
	}
	if got := p.AllocatePort("/b"); got != 6210 {
		t.Errorf("rejected root AllocatePort = %d, want 6210", got)
	}
}

// After a rename the old root still holds the port in memory; the persisted
// record under the new root must win it.
func TestPortAllocator_SeedEvictsStaleRoot(t *testing.T) {
	p := NewPortAllocator(6200, 10)
	p.AllocatePort("/old")
	if rejected := p.Seed([]PortSeed{{Root: "/new", Port: 6200}}); rejected != nil {
		t.Fatalf("Seed() rejected = %v, want none", rejected)
	}
	if _, ok := p.GetPort("/old"); ok {
		t.Error("stale root should lose its colliding allocation")
	}
	if got, _ := p.GetPort("/new"); got != 6200 {
		t.Errorf("GetPort(/new) = %d, want 6200", got)
	}
}

func TestPortAllocator_ReleasedPortIsReused(t *testing.T) {
	p := NewPortAllocator(6200, 10)
	p.AllocatePort("/a")
	p.AllocatePort("/b")
	p.ReleasePort("/a")
	if got := p.AllocatePort("/c"); got != 6200 {
		t.Errorf("AllocatePort(/c) = %d, want released 6200", got)
	}
}

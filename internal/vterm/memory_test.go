package vterm

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// Memory measurements for one center tab's VTerm. Gated behind
// MEDUSA_VTERM_MEM=1 because they allocate hundreds of MB.

const (
	memTestWidth  = 250
	memTestHeight = 50
	memTestLines  = 50000
)

func heapStats() (inuse, alloc uint64) {
	runtime.GC()
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return ms.HeapInuse, ms.HeapAlloc
}

func realisticOutput(lines int, uniqueLinks bool) []byte {
	var b strings.Builder
	body := strings.Repeat("lorem ipsum dolor sit amet ", 5)[:100]
	for i := 0; i < lines; i++ {
		fmt.Fprintf(&b, "\x1b[1;38;5;%dm%05d\x1b[0m ", i%256, i%100000)
		if i%10 == 0 {
			uri := "https://gitlab.example.com/services/protos/-/merge_requests/1638"
			if uniqueLinks {
				uri = fmt.Sprintf("https://gitlab.example.com/mr/%d", i)
			}
			fmt.Fprintf(&b, "\x1b]8;;%s\x1b\\services/protos!1638\x1b]8;;\x1b\\ ", uri)
		}
		fmt.Fprintf(&b, "\x1b[38;2;200;100;50m%s\x1b[0m\r\n", body)
	}
	return []byte(b.String())
}

func skipUnlessMemEnabled(t *testing.T) {
	t.Helper()
	if testing.Short() || !memEnabled() {
		t.Skip("set MEDUSA_VTERM_MEM=1 to run vterm memory measurements")
	}
}

func memEnabled() bool {
	return strings.TrimSpace(os.Getenv("MEDUSA_VTERM_MEM")) == "1"
}

func TestVTermMemoryFootprint(t *testing.T) {
	skipUnlessMemEnabled(t)
	t.Logf("sizeof(Cell)=%d sizeof(Style)=%d", unsafe.Sizeof(Cell{}), unsafe.Sizeof(Style{}))
	for _, w := range []int{200, 250, 300} {
		t.Logf("theoretical full scrollback w=%d: %.1f MB", w,
			float64(MaxScrollback*w*int(unsafe.Sizeof(Cell{})))/(1<<20))
	}

	data := realisticOutput(memTestLines, false)
	cases := []struct {
		name  string
		setup func() *VTerm
	}{
		{"default_tab", func() *VTerm {
			v := New(memTestWidth, memTestHeight)
			v.AllowAltScreenScrollback = true
			v.Write(data)
			return v
		}},
		{"fullscreen_tab_stream_only", func() *VTerm {
			v := New(memTestWidth, memTestHeight)
			v.AllowAltScreenScrollback = true
			v.AppFullscreen = true
			v.Write(data)
			return v
		}},
		{"fullscreen_tab_with_prepended_capture", func() *VTerm {
			v := New(memTestWidth, memTestHeight)
			v.AllowAltScreenScrollback = true
			v.AppFullscreen = true
			v.PrependScrollback(realisticOutput(MaxScrollback, false))
			return v
		}},
		{"unique_links", func() *VTerm {
			v := New(memTestWidth, memTestHeight)
			v.AllowAltScreenScrollback = true
			v.Write(realisticOutput(memTestLines, true))
			return v
		}},
		{"resize_churn_then_output", func() *VTerm {
			v := New(memTestWidth, memTestHeight)
			v.AllowAltScreenScrollback = true
			v.Write(data[:len(data)/2])
			for i := 0; i < 200; i++ {
				v.Resize(80+i%3, 20+i%5)
				v.Resize(memTestWidth, memTestHeight)
			}
			v.Write(data[len(data)/2:])
			return v
		}},
	}
	for _, tc := range cases {
		inuse0, alloc0 := heapStats()
		v := tc.setup()
		inuse1, alloc1 := heapStats()
		t.Logf("%-40s inuse=%6.1f MB alloc=%6.1f MB scrollback=%5d cap=%5d links=%4d rowlen=%d",
			tc.name, float64(inuse1-inuse0)/(1<<20), float64(alloc1-alloc0)/(1<<20),
			len(v.Scrollback), cap(v.Scrollback), v.LinkTableLen(), lastRowLen(v))
		runtime.KeepAlive(v)
	}
}

func lastRowLen(v *VTerm) int {
	if len(v.Scrollback) == 0 {
		return 0
	}
	return len(v.Scrollback[len(v.Scrollback)-1])
}

// fullscreenFrame mimics one Claude fullscreen repaint: a DEC 2026 sync region
// with every row repositioned and repainted.
func fullscreenFrame(width, height, seq int) []byte {
	var b strings.Builder
	b.WriteString("\x1b[?2026h")
	body := strings.Repeat("x", width-10)
	for y := 1; y <= height; y++ {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;%dm%08d %s\x1b[0m", y, (y+seq)%256, seq, body)
	}
	b.WriteString("\x1b[?2026l")
	return []byte(b.String())
}

func BenchmarkFullscreenFrame(b *testing.B) {
	const width, height = 135, 61
	v := New(width, height)
	v.AllowAltScreenScrollback = true
	v.AppFullscreen = true
	v.Write([]byte("\x1b[?1049h\x1b[?1002h"))
	frames := make([][]byte, 16)
	for i := range frames {
		frames[i] = fullscreenFrame(width, height, i)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v.Write(frames[i%len(frames)])
	}
	b.StopTimer()
	if len(v.Scrollback) != 0 {
		b.Fatalf("fullscreen frames leaked into scrollback: %d rows", len(v.Scrollback))
	}
}

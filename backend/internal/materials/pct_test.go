package materials

import "testing"

// TestPct (UX6-T01s): a rounded share never reads 100 unless everything is done.
func TestPct(t *testing.T) {
	for _, c := range []struct {
		done, total int64
		want        int // -1: nil
	}{{999, 1000, 99}, {995, 1000, 99}, {1000, 1000, 100}, {0, 10, 0}, {1, 3, 33}, {2, 3, 67}, {3, 8, 38}, {5, 0, -1}, {0, 0, -1}} {
		got := pct(c.done, c.total)
		switch {
		case c.want < 0 && got != nil, c.want >= 0 && (got == nil || *got != c.want):
			t.Errorf("pct(%d, %d) = %v, want %d", c.done, c.total, got, c.want)
		}
	}
}

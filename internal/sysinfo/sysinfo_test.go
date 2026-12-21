package sysinfo

import "testing"

func TestGetMemoryMbFastAndValid(t *testing.T) {
	tot, avail := GetMemoryMb()
	if tot < 512 {
		t.Fatalf("expected total RAM >= 512 MB, got %d MB", tot)
	}
	if avail < 256 || avail > tot {
		t.Fatalf("expected 256 <= avail (%d) <= total (%d)", avail, tot)
	}
	// Second call should hit cache cleanly.
	tot2, avail2 := GetMemoryMb()
	if tot2 != tot || avail2 != avail {
		t.Fatalf("expected cached memory values (%d,%d), got (%d,%d)", tot, avail, tot2, avail2)
	}
}

//go:build linux || darwin

package strengthen

import "testing"

// TestGroupMembersFromFiltersAndSorts pins the shared filter: live members only, newest first, nil on no match.
func TestGroupMembersFromFiltersAndSorts(t *testing.T) {
	procs := []groupProc{
		{pid: 10, pgid: 7, start: 100},
		{pid: 11, pgid: 7, start: 300},
		{pid: 12, pgid: 7, start: 200, zombie: true},
		{pid: 13, pgid: 8, start: 400},
		{pid: 14, pgid: 7, start: 250},
	}
	got := groupMembersFrom(procs, 7)
	want := []int{11, 14, 10}
	if len(got) != len(want) {
		t.Fatalf("members = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("members = %v, want %v", got, want)
		}
	}
	for _, pgid := range []int{0, -1, 9} {
		if got := groupMembersFrom(procs, pgid); got != nil {
			t.Errorf("pgid %d = %v, want nil", pgid, got)
		}
	}
	if got := groupMembersFrom(nil, 7); got != nil {
		t.Errorf("empty table = %v, want nil", got)
	}
	if got := groupMembersFrom([]groupProc{{pid: 20, pgid: 7, start: 1, zombie: true}}, 7); got != nil {
		t.Errorf("zombie-only group = %v, want nil", got)
	}
}

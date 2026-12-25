package model

import (
	"fmt"
	"slices"
	"testing"
)

// Uzun listeler reddedilmez, kırpılır; agent'ın sırası değişse de aynı girdiler kalır.
func TestLimitListsKeepsTheSameEntriesWhateverTheOrder(t *testing.T) {
	names := func(reverse bool) (kept []string, dropped int) {
		var r MetricsIngestRequest
		for i := range maxReportContainers + 5 {
			r.DockerContainers = append(r.DockerContainers, DockerContainerReport{Name: fmt.Sprintf("c-%05d", i)})
		}
		for i := range maxReportDisks + 3 {
			r.Disk = append(r.Disk, DiskUsage{Mount: fmt.Sprintf("/m-%05d", i)})
		}
		if reverse {
			slices.Reverse(r.DockerContainers)
			slices.Reverse(r.Disk)
		}
		c, d := r.LimitLists()
		if d != 3 || len(r.Disk) != maxReportDisks || r.Disk[0].Mount != "/m-00000" {
			t.Fatalf("disks: dropped %d, kept %d, first %q", d, len(r.Disk), r.Disk[0].Mount)
		}
		for _, x := range r.DockerContainers {
			kept = append(kept, x.Name)
		}
		return kept, c
	}
	a, dropped := names(false)
	b, _ := names(true)
	if dropped != 5 || len(a) != maxReportContainers || !slices.Equal(a, b) {
		t.Fatalf("dropped %d, kept %d, same entries: %v", dropped, len(a), slices.Equal(a, b))
	}
}

func TestLimitListsLeavesNormalReportsAlone(t *testing.T) {
	r := MetricsIngestRequest{DockerContainers: []DockerContainerReport{{Name: "b"}, {Name: "a"}}, Disk: []DiskUsage{{Mount: "/z"}, {Mount: "/"}}}
	if c, d := r.LimitLists(); c != 0 || d != 0 || r.DockerContainers[0].Name != "b" || r.Disk[0].Mount != "/z" {
		t.Fatalf("a normal report was changed: %+v (dropped %d, %d)", r, c, d)
	}
}

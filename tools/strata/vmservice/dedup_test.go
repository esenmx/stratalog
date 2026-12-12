package vmservice

import (
	"fmt"
	"testing"
)

func TestDedupPrunesWorkerIsolatesButKeepsMain(t *testing.T) {
	d := NewDedup()
	d.Observe(rec("isolates/main", "main", 0, 1))
	// Every compute() / Isolate.run call is a new isolate.
	for i := range 3 * maxIsolates {
		if keep, restarted := d.Observe(rec(fmt.Sprintf("isolates/w%d", i), "worker", 0, 1)); !keep || restarted {
			t.Fatalf("worker %d: keep %v restarted %v, want true false", i, keep, restarted)
		}
	}
	if len(d.isolates) > maxIsolates {
		t.Errorf("tracking %d isolates, want at most %d", len(d.isolates), maxIsolates)
	}
	if keep, restarted := d.Observe(rec("isolates/main", "main", 0, 1)); keep || restarted {
		t.Errorf("main's repeat after pruning: keep %v restarted %v, want false false", keep, restarted)
	}
}

func TestDedupNamesUnnamedRecordFromVM(t *testing.T) {
	d := NewDedup()
	d.Observe(rec("isolates/main", "main", 0, 1))
	d.ObserveVM(VMInfo{Isolates: []IsolateInfo{{ID: "isolates/w", Name: "worker"}}})
	if keep, restarted := d.Observe(rec("isolates/w", "", 0, 1)); !keep || restarted {
		t.Errorf("unnamed record from a VM-named worker: keep %v restarted %v, want true false", keep, restarted)
	}
}

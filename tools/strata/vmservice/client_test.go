package vmservice

import (
	"fmt"
	"testing"
	"time"

	"github.com/esenmx/stratalog/tools/strata/internal/vmtest"
)

func TestPendingCallAnswersWhileRecordsGoUnread(t *testing.T) {
	const n = 5
	url := vmtest.Serve(t, func(c vmtest.Call) vmtest.End {
		if c.Method == "getVM" {
			// The app logs while the client waits on its getVM reply.
			for seq := range int64(n) {
				event(c, "isolates/1", "main", wireRecordAt(seq+1, epoch, fmt.Sprintf("seq %d", seq+1)))
			}
		}
		return c.Reply(map[string]any{"type": "Success", "startTime": 1000, "isolates": []any{}})
	})

	ctx, _, c := dialFake(t, url, time.Second)
	if err := c.Listen(ctx); err != nil {
		t.Fatal(err)
	}
	if vm, err := c.InspectVM(ctx); err != nil || vm.StartTime != 1000 {
		t.Fatalf("InspectVM behind %d unread live records = StartTime %d, %v, want 1000, nil", n, vm.StartTime, err)
	}
	for want := range int64(n) {
		select {
		case r := <-c.Records():
			if r.Seq != want+1 {
				t.Fatalf("record seq %d, want %d: live records out of order", r.Seq, want+1)
			}
		case <-ctx.Done():
			t.Fatalf("record %d of %d never delivered", want+1, n)
		}
	}
}

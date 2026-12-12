package vmservice

import (
	"fmt"
	"testing"
	"time"
)

func TestPendingCallAnswersWhileRecordsGoUnread(t *testing.T) {
	const n = 5
	url := serveRPC(t, func(c rpcCall) bool {
		if c.Method == "getVM" {
			// The app logs while the client waits on its getVM reply.
			for seq := range int64(n) {
				c.event("isolates/1", "main", wireRecordAt(seq+1, epoch, fmt.Sprintf("seq %d", seq+1)))
			}
		}
		c.reply(map[string]any{"type": "Success", "isolates": []any{}})
		return true
	})

	ctx, _, c := dialFake(t, url, time.Second)
	if err := c.Listen(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.InspectVM(ctx); err != nil {
		t.Fatalf("InspectVM behind %d unread live records: %v", n, err)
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

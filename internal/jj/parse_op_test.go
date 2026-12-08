package jj_test

import (
	"testing"

	"github.com/M1n-74316D65/jj-cliente/internal/jj"
)

func TestParseOpLog(t *testing.T) {
	input := "" +
		`{"id":"op2","parents":["op1"],"time":{"start":"2026-12-08T19:00:01.100+00:00","end":"2026-12-08T19:00:01.125+00:00"},"description":"snapshot working copy","hostname":"workstation","username":"alice","is_snapshot":true,"workspace_name":"ws2","attributes":{"args":"jj status"}}` + "\r\n" +
		`{"id":"op1","parents":["0000"],"time":{"start":"2026-12-08T19:00:00+00:00","end":"2026-12-08T19:00:00.050+00:00"},"description":"add workspace 'default'","hostname":"workstation","username":"alice","is_snapshot":false,"workspace_name":null,"attributes":{}}` + "\n"

	got, err := jj.ParseOpLog([]byte(input))
	if err != nil {
		t.Fatalf("ParseOpLog failed: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(got) = %d, want 2", len(got))
	}

	op0 := got[0]
	if op0.ID != "op2" || len(op0.Parents) != 1 || op0.Parents[0] != "op1" {
		t.Fatalf("op0 ID/Parents mismatch: %+v", op0)
	}
	if op0.Time.Start != "2026-12-08T19:00:01.100+00:00" || op0.Time.End != "2026-12-08T19:00:01.125+00:00" {
		t.Fatalf("op0.Time = %+v", op0.Time)
	}
	if op0.Description != "snapshot working copy" || op0.Hostname != "workstation" || op0.Username != "alice" || op0.WorkspaceName != "ws2" || !op0.IsSnapshot {
		t.Fatalf("op0 fields mismatch: %+v", op0)
	}

	op1 := got[1]
	if op1.ID != "op1" || op1.IsSnapshot || op1.WorkspaceName != "" {
		t.Fatalf("op1 fields mismatch: %+v", op1)
	}

	// Verify composite literal compatibility with anonymous Time struct.
	_ = jj.OpEntry{
		ID:            "op2",
		Time:          struct{ Start, End string }{Start: "a", End: "b"},
		Username:      "alice",
		Hostname:      "workstation",
		WorkspaceName: "ws2",
		IsSnapshot:    true,
	}
}

func TestParseOpLog_EmptyAndErrors(t *testing.T) {
	got, err := jj.ParseOpLog([]byte("\r\n"))
	if err != nil {
		t.Fatalf("ParseOpLog empty failed: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("len(got) = %d, want 0", len(got))
	}

	for _, bad := range []string{
		"{bad\n",
		`{"username":"alice"}` + "\n",
	} {
		if _, err := jj.ParseOpLog([]byte(bad)); err == nil {
			t.Fatalf("ParseOpLog(%q) unexpectedly succeeded", bad)
		}
	}
}

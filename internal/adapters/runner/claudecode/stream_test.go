package claudecode

import (
	"strings"
	"testing"
)

func TestPumpKeepsReadingAfterAnOversizedLine(t *testing.T) {
	events := `{"type":"result","result":"` + strings.Repeat("x", 16*1024*1024) + `"}` + "\n" +
		`{"type":"result","result":"after"}` + "\n"
	r := strings.NewReader(events)
	s := newStream("claude", t.TempDir(), nil, nil)
	if err := s.pump(r); err != nil {
		t.Fatalf("pump: %v", err)
	}
	if r.Len() != 0 || s.summary != "after" {
		t.Errorf("%d bytes left unread, summary %.20q", r.Len(), s.summary)
	}
}

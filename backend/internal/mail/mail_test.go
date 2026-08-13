package mail

import (
	"context"
	"testing"
)

func TestDevSenderRecordsMessages(t *testing.T) {
	s := NewDevSender()
	if _, ok := s.Last(); ok {
		t.Fatal("Last() on empty sender should return ok=false")
	}

	msg1 := Message{To: "a@example.com", Subject: "one", Body: "body one"}
	msg2 := Message{To: "b@example.com", Subject: "two", Body: "body two"}
	if err := s.Send(context.Background(), msg1); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if err := s.Send(context.Background(), msg2); err != nil {
		t.Fatalf("Send: %v", err)
	}

	last, ok := s.Last()
	if !ok || last != msg2 {
		t.Errorf("Last() = %+v,%v, want %+v,true", last, ok, msg2)
	}

	all := s.Sent()
	if len(all) != 2 || all[0] != msg1 || all[1] != msg2 {
		t.Errorf("Sent() = %+v, want [%+v %+v]", all, msg1, msg2)
	}
}

func TestDevSenderCapsRecordedMessages(t *testing.T) {
	s := NewDevSender()
	for i := 0; i < maxRecorded+10; i++ {
		if err := s.Send(context.Background(), Message{To: "x@example.com"}); err != nil {
			t.Fatalf("Send: %v", err)
		}
	}
	if len(s.Sent()) != maxRecorded {
		t.Errorf("len(Sent()) = %d, want %d", len(s.Sent()), maxRecorded)
	}
}

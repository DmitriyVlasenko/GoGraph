package live

import (
	"testing"
	"time"
)

func TestLensOffByDefault(t *testing.T) {
	var l Lens
	l.Publish(Event{Tool: "search"})
	if past, _, cancel := l.Subscribe(0); len(past) != 0 {
		t.Errorf("an off lens kept %d events", len(past))
	} else {
		cancel()
	}
}

// Subscribe hands over history and live events with no gap and no repeat,
// and a viewer that does not read never blocks a tool call.
func TestLensHistoryLiveAndSlowSubscriber(t *testing.T) {
	var l Lens
	l.Enable()
	for i := 0; i < histSize+5; i++ {
		l.Publish(Event{Tool: "search"})
	}
	past, ch, cancel := l.Subscribe(0)
	if len(past) != histSize || past[0].Seq != 6 || past[len(past)-1].Seq != histSize+5 {
		t.Fatalf("history: %d events, seq %d..%d; want the last %d", len(past), past[0].Seq, past[len(past)-1].Seq, histSize)
	}
	if past[0].Time == 0 || past[0].Nodes == nil {
		t.Errorf("Publish did not stamp the time or normalize nodes: %+v", past[0])
	}
	if after, _, c := l.Subscribe(histSize + 3); len(after) != 2 {
		t.Errorf("Subscribe(after) replayed %d events, want 2", len(after))
	} else {
		c()
	}

	// Nobody reads ch: publishing far past its buffer must still return.
	done := make(chan struct{})
	go func() {
		for i := 0; i < 3*subBuf; i++ {
			l.Publish(Event{Tool: "trace"})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Publish blocked on a subscriber that does not read")
	}
	if got := len(ch); got != subBuf {
		t.Errorf("subscriber buffered %d events, want %d (the rest dropped)", got, subBuf)
	}
	if ev := <-ch; ev.Seq != histSize+6 {
		t.Errorf("first live event seq %d, want %d: a gap or repeat after history", ev.Seq, histSize+6)
	}

	cancel()
	for len(ch) > 0 {
		<-ch
	}
	l.Publish(Event{Tool: "symbol"})
	if len(ch) != 0 {
		t.Error("a cancelled subscriber still receives events")
	}
}

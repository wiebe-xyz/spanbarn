package livetail

import (
	"sync"
	"testing"
	"time"

	"github.com/wiebe-xyz/spanbarn/internal/model"
)

func recv(t *testing.T, s *Subscriber) model.SpanRecord {
	t.Helper()
	select {
	case r := <-s.C:
		return r
	case <-time.After(time.Second):
		t.Fatal("no record delivered")
		return model.SpanRecord{}
	}
}

func TestPublishReachesEverySubscriber(t *testing.T) {
	b := NewBroadcaster()
	a, c := b.Subscribe(4), b.Subscribe(4)
	if b.SubscriberCount() != 2 {
		t.Fatalf("count = %d", b.SubscriberCount())
	}
	b.Publish(model.SpanRecord{Name: "x"})
	for _, s := range []*Subscriber{a, c} {
		if got := recv(t, s); got.Name != "x" {
			t.Fatalf("got %q", got.Name)
		}
	}
}

func TestUnsubscribeStopsDelivery(t *testing.T) {
	b := NewBroadcaster()
	s := b.Subscribe(4)
	b.Unsubscribe(s)
	if b.SubscriberCount() != 0 {
		t.Fatalf("count = %d", b.SubscriberCount())
	}
	b.Publish(model.SpanRecord{Name: "x"})
	select {
	case r := <-s.C:
		t.Fatalf("delivered %q after unsubscribe", r.Name)
	default:
	}
	select {
	case <-s.done:
	default:
		t.Fatal("unsubscribe left the subscriber open")
	}
}

func TestPublishDropsForASlowSubscriberOnly(t *testing.T) {
	b := NewBroadcaster()
	slow, fast := b.Subscribe(1), b.Subscribe(8)
	for i := 0; i < 3; i++ {
		b.Publish(model.SpanRecord{Name: "r"})
	}
	if len(slow.C) != 1 {
		t.Fatalf("slow buffer holds %d, want 1", len(slow.C))
	}
	if len(fast.C) != 3 {
		t.Fatalf("fast buffer holds %d, want 3", len(fast.C))
	}
}

func TestSubscribeDefaultsTheBuffer(t *testing.T) {
	b := NewBroadcaster()
	for _, size := range []int{0, -5} {
		if got := cap(b.Subscribe(size).C); got != 100 {
			t.Fatalf("Subscribe(%d) buffer = %d, want 100", size, got)
		}
	}
}

func TestCloseTwiceDoesNotPanic(t *testing.T) {
	s := NewBroadcaster().Subscribe(1)
	s.Close()
	s.Close()
}

func TestConcurrentPublishAndSubscribe(t *testing.T) {
	b := NewBroadcaster()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s := b.Subscribe(2)
			b.Unsubscribe(s)
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				b.Publish(model.SpanRecord{})
			}
		}()
	}
	wg.Wait()
	if b.SubscriberCount() != 0 {
		t.Fatalf("count = %d", b.SubscriberCount())
	}
}

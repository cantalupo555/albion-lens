package main

import (
	"bytes"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cantalupo555/albion-lens/internal/tui"
	"github.com/cantalupo555/albion-lens/pkg/backend"
	"github.com/cantalupo555/albion-lens/pkg/photon"
)

// ============================================
// enqueueInitialStatus tests
// ============================================

func TestEnqueueInitialStatusSendsWhenSpace(t *testing.T) {
	ch := make(chan tui.BulkEventMsg, 1)
	now := time.Date(2026, 12, 6, 15, 4, 5, 0, time.UTC)
	if !enqueueInitialStatus(ch, now) {
		t.Fatal("enqueueInitialStatus returned false with an empty channel")
	}
	select {
	case batch := <-ch:
		if len(batch) != 1 || batch[0].Type != "info" || batch[0].Message != "Waiting for Albion Online traffic..." || !batch[0].Timestamp.Equal(now) {
			t.Errorf("batch = %#v, want one info event with the status message at the injected time", batch)
		}
	default:
		t.Fatal("enqueueInitialStatus did not enqueue the status event")
	}
}

func TestEnqueueInitialStatusDoesNotBlockWhenFull(t *testing.T) {
	ch := make(chan tui.BulkEventMsg, 1)
	ch <- tui.BulkEventMsg{{Type: "filler", Message: "filler"}}

	done := make(chan bool, 1)
	go func() {
		done <- enqueueInitialStatus(ch, time.Now())
	}()

	select {
	case ok := <-done:
		if ok {
			t.Error("enqueueInitialStatus queued into a full channel")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("enqueueInitialStatus blocked on a full channel")
	}
}

// ============================================
// newNotifier tests
// ============================================

func TestNotifierSendsToBulkChannel(t *testing.T) {
	ch := make(chan tui.BulkEventMsg, 1)
	var uiDone atomic.Bool
	out := &bytes.Buffer{}
	notify := newNotifier(ch, &uiDone, out)

	before := time.Now()
	notify("warning", "hello")
	after := time.Now()

	select {
	case batch := <-ch:
		if len(batch) != 1 || batch[0].Type != "warning" || batch[0].Message != "hello" || batch[0].Timestamp.Before(before) || batch[0].Timestamp.After(after) {
			t.Errorf("batch = %#v, want one warning event with message hello at the call time", batch)
		}
	default:
		t.Fatal("notifier did not send to the bulk channel")
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty on successful enqueue", out.String())
	}
}

func TestNotifierFallsBackWhenChannelFull(t *testing.T) {
	ch := make(chan tui.BulkEventMsg, 1)
	ch <- tui.BulkEventMsg{{Type: "filler", Message: "filler"}}
	var uiDone atomic.Bool
	var out bytes.Buffer
	notify := newNotifier(ch, &uiDone, &out)

	notify("warning", "dropped message")

	if !strings.Contains(out.String(), "dropped message") {
		t.Errorf("stdout fallback = %q, want it to contain the dropped message", out.String())
	}
}

func TestNotifierUsesOutputAfterUIDone(t *testing.T) {
	ch := make(chan tui.BulkEventMsg, 1)
	var uiDone atomic.Bool
	var out bytes.Buffer
	notify := newNotifier(ch, &uiDone, &out)

	uiDone.Store(true)
	notify("info", "post-ui")

	if !strings.Contains(out.String(), "post-ui") {
		t.Errorf("post-ui output = %q, want it to contain the message", out.String())
	}
	select {
	case batch := <-ch:
		t.Errorf("notifier queued %#v after uiDone; want stdout only", batch)
	default:
	}
}

// ============================================
// bridgeEvents tests
// ============================================

func TestBridgeEventsBatching(t *testing.T) {
	eventsCh := make(chan backend.GameEvent, 10)
	bulkCh := make(chan tui.BulkEventMsg, 5)

	go bridgeEvents(eventsCh, bulkCh, func() *photon.Stats { return nil })
	defer close(eventsCh)

	eventsCh <- backend.GameEvent{Type: backend.EventTypeInfo, Message: "event1"}
	eventsCh <- backend.GameEvent{Type: backend.EventTypeInfo, Message: "event2"}

	select {
	case batch := <-bulkCh:
		if len(batch) != 2 {
			t.Errorf("expected 2 events in batch, got %d", len(batch))
		}
		if batch[0].Message != "event1" {
			t.Errorf("expected first event message 'event1', got %q", batch[0].Message)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timeout waiting for timer-flushed batch")
	}
}

func TestBridgeEventsFlushOnBatchFull(t *testing.T) {
	eventsCh := make(chan backend.GameEvent, 200)
	bulkCh := make(chan tui.BulkEventMsg, 5)

	go bridgeEvents(eventsCh, bulkCh, func() *photon.Stats { return nil })
	defer close(eventsCh)

	for i := 0; i < eventBatchSize; i++ {
		eventsCh <- backend.GameEvent{Type: backend.EventTypeInfo, Message: "batch event"}
	}

	select {
	case batch := <-bulkCh:
		if len(batch) != eventBatchSize {
			t.Errorf("expected %d events in full batch, got %d", eventBatchSize, len(batch))
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("timeout waiting for full-batch flush")
	}
}

func TestBridgeEventsChannelClose(t *testing.T) {
	eventsCh := make(chan backend.GameEvent, 10)
	bulkCh := make(chan tui.BulkEventMsg, 5)

	done := make(chan struct{})
	go func() {
		bridgeEvents(eventsCh, bulkCh, func() *photon.Stats { return nil })
		close(done)
	}()

	eventsCh <- backend.GameEvent{Type: backend.EventTypeInfo, Message: "final event"}
	close(eventsCh)

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("bridgeEvents did not return after channel close")
	}

	// Final flush should have delivered the buffered event
	select {
	case batch := <-bulkCh:
		if len(batch) != 1 {
			t.Errorf("expected 1 event in final flush, got %d", len(batch))
		}
	case <-time.After(200 * time.Millisecond):
		// Acceptable if already flushed via timer
	}
}

func TestBridgeEventsDropWhenFull(t *testing.T) {
	eventsCh := make(chan backend.GameEvent, 200)
	bulkCh := make(chan tui.BulkEventMsg, 1)

	stats := photon.NewStats()
	go bridgeEvents(eventsCh, bulkCh, func() *photon.Stats { return stats })

	// Fill bulkCh to capacity so sends fail
	bulkCh <- tui.BulkEventMsg{{Type: "blocker", Message: "filler"}}

	// Send enough events to fill the buffer and trigger a flush
	for i := 0; i < eventBatchSize; i++ {
		eventsCh <- backend.GameEvent{Type: backend.EventTypeInfo, Message: "to be dropped"}
	}

	// Wait for drops to be counted (poll up to 1 second)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if stats.GetEventsDropped() >= eventBatchSize {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	dropped := stats.GetEventsDropped()
	if dropped == 0 {
		t.Error("expected dropped events > 0 when bulk channel is full")
	}

	close(eventsCh)
}

func TestBridgeEventsEmptyFlushSendsNothing(t *testing.T) {
	eventsCh := make(chan backend.GameEvent, 10)
	bulkCh := make(chan tui.BulkEventMsg, 5)

	go bridgeEvents(eventsCh, bulkCh, func() *photon.Stats { return nil })

	// Wait for at least one flush interval with no events
	time.Sleep(eventFlushInterval * 2)

	select {
	case <-bulkCh:
		t.Error("expected no batch when buffer is empty")
	default:
		// Success: nothing sent
	}

	close(eventsCh)
}

// ============================================
// Constants tests
// ============================================

func TestConstantsHaveExpectedValues(t *testing.T) {
	if bulkEventChannelSize != 5 {
		t.Errorf("expected bulkEventChannelSize=5, got %d", bulkEventChannelSize)
	}
	if statsChannelSize != 10 {
		t.Errorf("expected statsChannelSize=10, got %d", statsChannelSize)
	}
	if eventBatchSize != 50 {
		t.Errorf("expected eventBatchSize=50, got %d", eventBatchSize)
	}
	if eventFlushInterval != 50*time.Millisecond {
		t.Errorf("expected eventFlushInterval=50ms, got %v", eventFlushInterval)
	}
}

func TestWriteVersionBanner(t *testing.T) {
	var stamped bytes.Buffer
	writeVersionBanner(&stamped, "9.9.9")
	if stamped.String() != "albion-lens 9.9.9\n" {
		t.Errorf("stamped banner = %q, want %q", stamped.String(), "albion-lens 9.9.9\n")
	}
	var unstamped bytes.Buffer
	writeVersionBanner(&unstamped, "")
	if unstamped.Len() != 0 {
		t.Errorf("unstamped banner = %q, want empty", unstamped.String())
	}
}

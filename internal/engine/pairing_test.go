package engine

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types/events"
)

func pendingPhonePair(t *testing.T, refresh func(context.Context) (string, error)) (*Manager, *session, <-chan Event) {
	t.Helper()
	m, s := fallbackSession(t, "socks5://127.0.0.1:1080")
	s.connecting = true
	s.qrCode = "qr"
	s.qrExpires = time.Now().Add(time.Minute)
	s.requestPair = func(ctx context.Context, phone string, push bool, client whatsmeow.PairClientType, name string) (string, error) {
		if phone != "5511999999999" || client != whatsmeow.PairClientChrome || name != "Chrome (Linux)" {
			t.Error("pairing identity changed")
		}
		if push {
			return "ABCD-EFGH", nil
		}
		return refresh(ctx)
	}
	updates := make(chan Event, 10)
	m.SetEventHandler(func(e Event) {
		if e.Event == PairingUpdated {
			updates <- e
		}
	})
	code, err := m.PairPhone(context.Background(), s.id, "5511999999999")
	if err != nil || code != "ABCD-EFGH" {
		t.Fatalf("initial code: %v", err)
	}
	waitPairingUpdate(t, updates)
	return m, s, updates
}

func waitPairingUpdate(t *testing.T, updates <-chan Event) {
	t.Helper()
	select {
	case e := <-updates:
		if e.Data != nil {
			t.Fatal("pairing credentials must never enter shared events")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing pairing update")
	}
}

func TestPairingRefreshUsesSamePhoneWithoutPush(t *testing.T) {
	var calls atomic.Int32
	resume := make(chan struct{})
	m, s, updates := pendingPhonePair(t, func(ctx context.Context) (string, error) {
		calls.Add(1)
		select {
		case <-resume:
			return "IJKL-MNOP", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	deadline := s.pairing.expires
	m.handleEvent(s, &events.PairCodeRefresh{})
	m.handleEvent(s, &events.PairCodeRefresh{})
	if state, ok := m.CurrentPairing(s.id); !ok || state.Code != "" || state.Status != "refreshing" {
		t.Fatal("old code still available")
	}
	close(resume)
	waitPairingUpdate(t, updates)
	state, ok := m.CurrentPairing(s.id)
	if !ok || state.Status != "ready" || state.Code != "IJKL-MNOP" || state.ExpiresIn <= 0 || calls.Load() != 1 || s.pairing.expires != deadline {
		t.Fatal("unexpected refreshed code, deadline or duplicate request")
	}
	m.handleEvent(s, &events.PairSuccess{})
	m.handleEvent(s, &events.PairCodeRefresh{})
	if _, ok := m.CurrentPairing(s.id); ok {
		t.Fatal("pairing survived successful link")
	}
}

func TestPairingRequiresManualRetry(t *testing.T) {
	for _, manual := range []bool{true, false} {
		var calls atomic.Int32
		m, s, updates := pendingPhonePair(t, func(context.Context) (string, error) {
			calls.Add(1)
			return "", errors.New("network failure")
		})
		m.handleEvent(s, &events.PairCodeRefresh{ForceManualRefresh: manual})
		waitPairingUpdate(t, updates)
		m.handleEvent(s, &events.PairCodeRefresh{})
		state, ok := m.CurrentPairing(s.id)
		if !ok || state.Code != "" || state.Status != "manual_required" || (manual && calls.Load() != 0) || (!manual && calls.Load() != 1) {
			t.Fatal("manual renewal must invalidate the old code and stop retries")
		}
		if _, err := m.PairPhone(context.Background(), s.id, "5511999999999"); err != nil {
			t.Fatal(err)
		}
		waitPairingUpdate(t, updates)
		if state, ok := m.CurrentPairing(s.id); !ok || state.Status != "ready" {
			t.Fatal("manual request failed")
		}
	}
}

func TestPairingDisconnectCancelsLateResponse(t *testing.T) {
	started := make(chan struct{})
	m, s, _ := pendingPhonePair(t, func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		return "LATE-CODE", nil
	})
	m.handleEvent(s, &events.PairCodeRefresh{})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("missing refresh")
	}
	if err := m.Disconnect(s.id); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.mu.RLock()
		busy := s.pairBusy
		s.mu.RUnlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("refresh was not canceled")
		}
		time.Sleep(time.Millisecond)
	}
	if _, ok := m.CurrentPairing(s.id); ok {
		t.Fatal("late response restored a disconnected pairing")
	}
}

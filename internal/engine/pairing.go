package engine

import (
	"context"
	"fmt"
	"time"

	"go.mau.fi/whatsmeow"
)

const (
	PairingUpdated = "pairing.updated"
	PairingWindow  = 160 * time.Second
)

// PairingState is only returned to the authenticated instance. Never persist
// it or put the code in the event hub, webhook queue or activity history.
type PairingState struct {
	Status    string `json:"status"`
	Code      string `json:"code,omitempty"`
	ExpiresIn int    `json:"expiresIn"`
}

type phonePairing struct {
	phone, code string
	expires     time.Time
	timer       *time.Timer
	cancel      context.CancelFunc
	manual      bool
}

// All pairing state is protected by session.mu. The pointer identifies a
// single pairing attempt so a late network response cannot revive a past one.
func (s *session) endPairingLocked() {
	s.qrCode = ""
	s.qrExpires = time.Time{}
	s.clearPairingLocked()
}

func (s *session) clearPairingLocked() {
	if p := s.pairing; p != nil {
		p.timer.Stop()
		if p.cancel != nil {
			p.cancel()
		}
		s.pairing = nil
	}
}

func (m *Manager) CurrentPairing(id string) (PairingState, bool) {
	s, err := m.get(id)
	if err != nil {
		return PairingState{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.pairing
	if p == nil || s.retired {
		return PairingState{}, false
	}
	remaining := time.Until(p.expires)
	if remaining <= 0 {
		return PairingState{}, false
	}
	state := PairingState{Status: "ready", Code: p.code, ExpiresIn: int((remaining + time.Second - 1) / time.Second)}
	if p.manual {
		state.Status = "manual_required"
	} else if p.code == "" {
		state.Status = "refreshing"
	}
	return state, true
}

func (m *Manager) startPairing(ctx context.Context, s *session, phone string) (string, error) {
	s.mu.Lock()
	if s.retired || !s.connecting || !s.reconnectAllowed || s.qrCode == "" || !time.Now().Before(s.qrExpires) || s.pairBusy {
		s.mu.Unlock()
		return "", ErrPairingUnavailable
	}
	s.clearPairingLocked()
	p := &phonePairing{phone: phone, expires: time.Now().Add(PairingWindow)}
	p.timer = time.AfterFunc(PairingWindow, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.pairing == p {
			s.clearPairingLocked()
		}
	})
	s.pairing = p
	s.pairBusy = true
	requestCtx, cancel := context.WithCancel(ctx)
	p.cancel = cancel
	s.mu.Unlock()
	return m.requestPairCode(requestCtx, s, p, true)
}

// Only react to a WhatsApp refresh request. The QR channel owns the socket
// lifetime, so a refresh never starts a new connection or extends its window.
func (m *Manager) refreshPairing(s *session, manual bool) {
	s.mu.Lock()
	p := s.pairing
	if p == nil || s.retired || p.manual || !time.Now().Before(p.expires) {
		s.mu.Unlock()
		return
	}
	if manual {
		p.manual = true
		p.code = ""
		if p.cancel != nil {
			p.cancel()
		}
		s.mu.Unlock()
		m.notifyPairing(s)
		return
	}
	if s.pairBusy {
		s.mu.Unlock()
		return
	}
	p.code = ""
	s.pairBusy = true
	ctx, cancel := context.WithTimeout(s.client.BackgroundEventCtx, 15*time.Second)
	p.cancel = cancel
	s.mu.Unlock()
	// Do not wait for an IQ response on the WhatsApp event handler.
	go m.requestPairCode(ctx, s, p, false)
}

func (m *Manager) requestPairCode(ctx context.Context, s *session, p *phonePairing, notifyPhone bool) (string, error) {
	code, err := s.requestPair(ctx, p.phone, notifyPhone, whatsmeow.PairClientChrome, "Chrome (Linux)")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pairBusy = false
	p.cancel()
	p.cancel = nil
	if s.pairing != p || s.retired || p.manual || !time.Now().Before(p.expires) {
		return "", ErrPairingUnavailable
	}
	if err != nil || code == "" {
		if notifyPhone {
			s.clearPairingLocked()
		} else {
			p.manual = true
			m.notifyPairing(s)
		}
		if err != nil {
			return "", fmt.Errorf("request pairing code: %w", err)
		}
		return "", ErrPairingUnavailable
	}
	p.code = code
	m.notifyPairing(s)
	return code, nil
}

func (m *Manager) notifyPairing(s *session) {
	// Only a signal: the SSE handler reads current state at delivery time.
	m.emit(newEvent(PairingUpdated, s.id, time.Now(), nil))
}

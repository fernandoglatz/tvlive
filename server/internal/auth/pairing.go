package auth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"fernandoglatz/tvlive/internal/store"
)

// ErrNotFound means the pairing code is unknown, expired or already used.
var ErrNotFound = store.ErrNotFound

// PairingTTL is how long a code shown on a TV stays valid.
const PairingTTL = 10 * time.Minute

// Pairings implements the pairing flow: the TV starts and polls, an admin approves.
type Pairings struct {
	Store *store.Store
	Now   func() time.Time
}

// Start creates a new 6-digit code for a TV.
func (p *Pairings) Start(label string) (string, error) {
	now := p.Now()
	for attempt := 0; attempt < 20; attempt++ {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", err
		}
		code := fmt.Sprintf("%06d", n.Int64())
		if existing, err := p.Store.GetPairing(code); err == nil {
			if existing.ExpiresAt.After(now) {
				continue // live code, pick another
			}
			if err := p.Store.DeletePairing(code); err != nil {
				return "", err
			}
		} else if !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
		if err := p.Store.CreatePairing(store.Pairing{Code: code, Label: label, ExpiresAt: now.Add(PairingTTL)}); err != nil {
			return "", err
		}
		return code, nil
	}
	return "", errors.New("no free pairing code")
}

// live returns the pairing when it exists and has not expired; expired ones are removed.
func (p *Pairings) live(code string) (store.Pairing, error) {
	pr, err := p.Store.GetPairing(code)
	if err != nil {
		return pr, err
	}
	if !pr.ExpiresAt.After(p.Now()) {
		_ = p.Store.DeletePairing(code)
		return pr, ErrNotFound
	}
	return pr, nil
}

// Poll reports "pending", or "approved" with the TV's token exactly once.
func (p *Pairings) Poll(code string) (token, status string, err error) {
	pr, err := p.live(code)
	if err != nil {
		return "", "", err
	}
	if pr.TVID == nil {
		return "", "pending", nil
	}
	if err := p.Store.DeletePairing(code); err != nil {
		return "", "", err
	}
	return pr.Token, "approved", nil
}

// Approve creates the TV for a pending code and keeps its token for the TV's next poll.
// An empty name uses the label the TV sent (its model).
func (p *Pairings) Approve(code, tvName string) (store.TV, error) {
	pr, err := p.live(code)
	if err != nil {
		return store.TV{}, err
	}
	if pr.TVID != nil {
		return store.TV{}, ErrNotFound
	}
	if tvName == "" {
		tvName = pr.Label
	}
	plain, hash := NewToken()
	tv, err := p.Store.CreateTV(tvName, hash)
	if err != nil {
		return store.TV{}, err
	}
	if err := p.Store.ApprovePairing(code, tv.ID, plain); err != nil {
		return store.TV{}, err
	}
	return tv, nil
}

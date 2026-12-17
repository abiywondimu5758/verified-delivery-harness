package relay

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type burstAPI struct {
	mu       sync.Mutex
	n        int
	replies  map[string]bool
	rejected bool
}

func (b *burstAPI) Next(ctx context.Context, _ int) (Item, error) {
	b.mu.Lock()
	b.n++
	n := b.n
	b.mu.Unlock()
	if n == 1 {
		return Item{MessageID: "slow", Kind: "call"}, nil
	}
	if n == 2 {
		return Item{MessageID: "fast", Kind: "call"}, nil
	}
	<-ctx.Done()
	return Item{}, ctx.Err()
}
func (b *burstAPI) Ack(context.Context, string) error { return nil }
func (b *burstAPI) Reply(_ context.Context, id string, _ any, _ error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.replies[id] = true
	if b.rejected && id == "fast" {
		return errors.New("rejected reply")
	}
	return nil
}

func TestRelayConcurrentCallDoesNotBlockAnotherDelivery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	api := &burstAPI{replies: map[string]bool{}, rejected: true}
	slowStarted := make(chan struct{})
	fastDone := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- RunConcurrent(ctx, api, func(ctx context.Context, item Item) (any, error) {
			if item.MessageID == "slow" {
				close(slowStarted)
				select {
				case <-fastDone:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			} else {
				select {
				case <-slowStarted:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				close(fastDone)
			}
			return map[string]bool{"ok": true}, nil
		}, 2)
	}()
	select {
	case <-fastDone:
	case <-ctx.Done():
		t.Fatal("fast delivery blocked behind slow delivery")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker failed to drain")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if !api.replies["slow"] || !api.replies["fast"] {
		t.Fatalf("replies = %v", api.replies)
	}
}

func TestRelayRejectsInvalidConcurrency(t *testing.T) {
	for _, n := range []int{0, 17} {
		if RunConcurrent(context.Background(), nil, nil, n) == nil {
			t.Fatal("accepted invalid concurrency")
		}
	}
}

type claimAPI struct {
	step, dispatchable int
	transient          bool
}

func (a *claimAPI) Next(context.Context, int) (Item, error) {
	a.step++
	if a.transient && a.step == 1 {
		return Item{}, errors.New("world returned HTTP 503")
	}
	if a.step <= 3 {
		return Item{MessageID: fmt.Sprintf("m%d", a.step), Kind: "call"}, nil
	}
	return Item{}, errors.New("stop")
}
func (a *claimAPI) Ack(_ context.Context, id string) error {
	if id == "m2" {
		return ErrNotClaimed
	}
	return nil
}
func (a *claimAPI) Reply(context.Context, string, any, error) error { return nil }
func TestRelayRetriesTransientPollAndSkipsUnclaimed(t *testing.T) {
	a := &claimAPI{transient: true}
	calls := 0
	err := Run(context.Background(), a, func(context.Context, Item) (any, error) { calls++; return map[string]any{}, nil })
	if err == nil || calls != 1 {
		t.Fatal("transient recovery or claim guard failed", calls, err)
	}
}

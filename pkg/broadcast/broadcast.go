package broadcast

import (
	"context"
	"sync"

	"github.com/google/uuid"
)

const DefaultBufLen = 10

type Relay[T any] struct {
	mu        sync.RWMutex
	listeners map[uuid.UUID]*listener[T]
	closed    bool
	closedCh  chan struct{}
}

func NewRelay[T any]() *Relay[T] {
	return &Relay[T]{
		listeners: make(map[uuid.UUID]*listener[T]),
		closedCh:  make(chan struct{}),
	}
}

// Notify guarantees delivery to all listeners but blocks until each channel accepts the message.
// It holds the read lock for the entire duration, so a slow or non-draining listener will delay
// Unregister (which needs the write lock) for as long as Notify is blocked on that listener's channel.
// Callers must ensure listeners always drain their channel (see Register).
func (r *Relay[T]) Notify(ctx context.Context, msg T) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.closed {
		return ErrAlreadyClosed
	}

	for _, client := range r.listeners {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case client.ch <- msg:
		}
	}

	return nil
}

// Broadcast is non blocking but does not guarantee delivery, and may get canceled with context
func (r *Relay[T]) Broadcast(ctx context.Context, msg T) error {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.closed {
		return ErrAlreadyClosed
	}

	for _, client := range r.listeners {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case client.ch <- msg:
		default:
		}
	}

	return nil
}

// Register adds a new listener to the relay.
// It is client responsibility to ALWAYS drain the channel.
func (r *Relay[T]) Register(bufLen int) (Listener[T], error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil, ErrAlreadyClosed
	}

	if bufLen <= 0 {
		bufLen = DefaultBufLen
	}

	id := uuid.New()
	ch := make(chan T, bufLen)

	l := &listener[T]{
		ch:            ch,
		relayClosedCh: r.closedCh,
		closeCh:       make(chan struct{}),
	}

	unsub := func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		delete(r.listeners, id)
		l.close()
	}

	l.unsubberFn = unsub
	r.listeners[id] = l

	return l, nil
}

// Close closes all listener channels. Consumers ranging over Ch() will drain any buffered
// messages and then exit naturally. Safe to call multiple times.
func (r *Relay[T]) Close() {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return
	}

	close(r.closedCh)
	r.closed = true

	for _, l := range r.listeners {
		l.close()
	}
	r.listeners = nil
}

func (r *Relay[T]) IsClosed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.closed
}

type Listener[T any] interface {
	// Ch returns the receive-only channel. Callers must always drain it — see Register.
	Ch() <-chan T

	// Send blocks until the message is delivered or ctx is canceled.
	Send(ctx context.Context, msg T) error

	// TrySend delivers the message if the channel has capacity, otherwise drops it and returns ErrMessageDropped.
	TrySend(ctx context.Context, msg T) error

	// Unregister removes this listener from the relay and closes its channel. Safe to call multiple times.
	Unregister()

	IsClosed() bool
}

type listener[T any] struct {
	ch            chan T
	mu            sync.RWMutex
	unsubberFn    func()
	relayClosedCh chan struct{}
	closed        bool
	closeOnce     sync.Once
	closeCh       chan struct{}
}

func (l *listener[T]) Send(ctx context.Context, msg T) error {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.closed {
		return ErrAlreadyClosed
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.relayClosedCh:
		return ErrAlreadyClosed
	case <-l.closeCh:
		return ErrAlreadyClosed
	case l.ch <- msg:
		return nil
	}
}

func (l *listener[T]) TrySend(ctx context.Context, msg T) error {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if l.closed {
		return ErrAlreadyClosed
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-l.relayClosedCh:
		return ErrAlreadyClosed
	case <-l.closeCh:
		return ErrAlreadyClosed
	case l.ch <- msg:
		return nil
	default:
		return ErrMessageDropped
	}
}

func (l *listener[T]) Ch() <-chan T {
	return l.ch
}

// Unregister removes the listener from the relay and closes its channel. Safe to call multiple times.
func (l *listener[T]) Unregister() {
	l.unsubberFn()
}

func (r *listener[T]) IsClosed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.closed
}

func (l *listener[T]) close() {
	l.closeOnce.Do(func() {
		close(l.closeCh)
	})

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.closed {
		return
	}

	l.closed = true
	close(l.ch)
}

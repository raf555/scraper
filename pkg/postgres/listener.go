package postgres

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgxlisten"
	"github.com/raf555/salome/melt/log"
)

// ErrListenerClosed is the cancel cause set by [Listener.Stop].
var ErrListenerClosed = errors.New("postgres: listener closed")

type ListenerConfig struct {
	ReconnectDelay time.Duration `env:"POSTGRES_LISTENER_RECONNECT_DELAY,default=5s"`
}

// ChannelHandler handles NOTIFY payloads sent on one Postgres channel.
type ChannelHandler struct {
	Channel string
	Handler pgxlisten.Handler
}

// Listener runs LISTEN on its own connection and dispatches notifications to
// the registered handlers. It reconnects after ReconnectDelay when the
// connection drops.
type Listener struct {
	listener *pgxlisten.Listener
	handlers int
	logger   *slog.Logger
	ctx      context.Context
	cancel   context.CancelCauseFunc
	done     chan error
}

// NewListener registers handlers on a listener that connects with pool's
// config. The connection sits outside the pool, so it never takes a pool slot.
// Call Start to begin listening.
//
// ctx carries values (logger, tracer) into handlers; its cancellation is
// ignored, use Stop instead.
func NewListener(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger, cfg ListenerConfig, handlers []ChannelHandler) *Listener {
	logger = logger.With(slog.String("label", "postgres_listener"))
	connCfg := pool.Config().ConnConfig

	l := &pgxlisten.Listener{
		Connect: func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, connCfg.Copy())
		},
		LogError: func(ctx context.Context, err error) {
			if errors.Is(context.Cause(ctx), ErrListenerClosed) {
				return
			}
			logger.ErrorContext(ctx, "postgres listener error", log.Error(err))
		},
		ReconnectDelay: cfg.ReconnectDelay,
	}
	for _, h := range handlers {
		l.Handle(h.Channel, h.Handler)
	}

	ctx, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	return &Listener{
		listener: l,
		handlers: len(handlers),
		logger:   logger,
		ctx:      ctx,
		cancel:   cancel,
		done:     make(chan error, 1),
	}
}

// Start listens in the background until Stop is called. With no handlers it
// does nothing.
func (l *Listener) Start() {
	if l.handlers == 0 {
		l.logger.WarnContext(l.ctx, "postgres listener has no handlers, not starting")
		l.done <- nil
		return
	}

	go func() {
		err := l.listener.Listen(l.ctx)
		if errors.Is(context.Cause(l.ctx), ErrListenerClosed) {
			err = nil
		}
		l.done <- err
	}()
	l.logger.InfoContext(l.ctx, "postgres listener started", slog.Int("handlers", l.handlers))
}

// Stop cancels listening and waits for the listener to exit or ctx to end.
func (l *Listener) Stop(ctx context.Context) error {
	l.cancel(ErrListenerClosed)
	select {
	case err := <-l.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

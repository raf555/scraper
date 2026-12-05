package handler

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/raf555/scraper/pkg/broadcast"
	"github.com/raf555/scraper/pkg/channel"

	"github.com/raf555/scraper/pkg/http/httperr"
	"github.com/raf555/scraper/pkg/http/server/handler/sse"

	"github.com/gin-gonic/gin"
)

var DefaultChannelLength = 10

type message = sse.Event

type StreamerFactory struct {
	closingCh channel.ClosingCh
}

func NewStreamerFactory(closingCh channel.ClosingCh) *StreamerFactory {
	return &StreamerFactory{
		closingCh: closingCh,
	}
}

func (s *StreamerFactory) Streamer(name string) *Streamer {
	return newStreamer(name, s.closingCh)
}

type Streamer struct {
	name      string
	closingCh channel.ClosingCh
	relay     *broadcast.Relay[sse.Event]
}

func newStreamer(name string, closingCh channel.ClosingCh) *Streamer {
	return &Streamer{
		name:      name,
		closingCh: closingCh,
		relay:     broadcast.NewRelay[sse.Event](),
	}
}

func (s *Streamer) Close() {
	s.relay.Close()
}

type StreamHandler[req any] = func(context.Context, *req, HandlerStreamer) error

type SimpleStreamHandler = func(context.Context, HandlerStreamer) error

func (s *Streamer) Broadcast(ctx context.Context, name string, data any) error {
	return s.relay.Broadcast(ctx, sse.Event{
		Event: name,
		Data:  data,
	})
}

func (s *Streamer) SimpleHandler(handler SimpleStreamHandler, opts ...HandlerOption) gin.HandlerFunc {
	return s.Handler(
		func(ctx context.Context, _ *struct{}, hs HandlerStreamer) error {
			return handler(ctx, hs)
		},
		NoopRequestBinder[struct{}],
		opts...,
	)
}

type HandlerStreamer interface {
	// Broadcast sends a message to all connected clients, including the caller.
	// Non-blocking: if a client's buffer is full the message is dropped for that client.
	Broadcast(name string, data any) error

	// Send sends a message only to this client.
	Send(name string, data any) error

	// WithClientWaitBeforeRetry instructs the client to wait duration milliseconds before reconnecting.
	WithClientWaitBeforeRetry(duration time.Duration) error

	// WithHeartbeat sends a ping event with empty data every interval.
	WithHeartbeat(interval time.Duration)
}

type handlerStreamer struct {
	ctx      context.Context
	self     broadcast.Listener[message]
	streamer *Streamer

	heartbeatMu     sync.Mutex
	heartbeatTicker *time.Ticker
	cancelHeartbeat context.CancelFunc
}

func (h *handlerStreamer) Broadcast(name string, data any) error {
	return h.streamer.relay.Broadcast(h.ctx, sse.Event{
		Event: name,
		Data:  data,
	})
}

func (h *handlerStreamer) Send(name string, data any) error {
	return h.send(sse.Event{Event: name, Data: data})
}

func (h *handlerStreamer) WithClientWaitBeforeRetry(duration time.Duration) error {
	return h.send(sse.Event{Retry: uint(duration.Milliseconds())})
}

func (h *handlerStreamer) WithHeartbeat(interval time.Duration) {
	h.heartbeatMu.Lock()
	defer h.heartbeatMu.Unlock()

	if h.cancelHeartbeat != nil {
		h.cancelHeartbeat()
	}
	if h.heartbeatTicker != nil {
		h.heartbeatTicker.Stop()
	}

	heartbeatCtx, cancel := context.WithCancel(h.ctx)
	h.cancelHeartbeat = cancel

	ticker := time.NewTicker(interval)
	h.heartbeatTicker = ticker

	go func() {
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				_ = h.Send("ping", map[string]any{})
			}
		}
	}()
}

func (h *handlerStreamer) send(msg message) error {
	return h.self.Send(h.ctx, msg)
}

// Handler binds the request, registers the client on the streamer, runs handler,
// then streams events to the client until it disconnects or the server closes.
func (s *Streamer) Handler[reqT any](
	handler StreamHandler[reqT],
	requestBinder RequestBinder[reqT],
	opts ...HandlerOption,
) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		wrappedCtx := &ginCtx{ctx}

		req, err := requestBinder(wrappedCtx)
		if err != nil {
			sendResponse(wrappedCtx, (*struct{})(nil), err)
			return
		}

		listener, err := s.relay.Register(DefaultChannelLength)
		if err != nil {
			sendResponse(wrappedCtx, (*struct{})(nil), httperr.Wrap(err, http.StatusServiceUnavailable, "Server is closing"))
			return
		}
		defer listener.Unregister()

		hs := &handlerStreamer{
			ctx:      ctx.Request.Context(),
			self:     listener,
			streamer: s,
		}

		go func() {
			select {
			case <-ctx.Request.Context().Done():
			case <-s.closingCh:
			}

			// force close when server is closing or client closes the connection
			listener.Unregister()
		}()

		ctx.Writer.Header().Set("Content-Type", "text/event-stream")
		ctx.Writer.Header().Set("Cache-Control", "no-cache")
		ctx.Writer.Header().Set("Connection", "keep-alive")
		ctx.Writer.Header().Set("X-Accel-Buffering", "no")
		ctx.Writer.Header().Set("Transfer-Encoding", "chunked")

		err = handler(wrappedCtx, req, hs)
		if err != nil {
			sendResponse(wrappedCtx, (*struct{})(nil), err)
			return
		}

		for msg := range listener.Ch() {
			ctx.Render(-1, msg)
			ctx.Writer.Flush()
		}
	}
}

package client

import (
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
)

type HTTPConfig struct {
	MaxIdleConnsPerHost int           `env:"HTTP_MAX_IDLE_CONNS_PER_HOST,default=10"`
	ClientTimeout       time.Duration `env:"HTTP_CLIENT_TIMEOUT,default=10s"`
}

// BuildHTTPClient builds an instrumented [http.Client].
func (h HTTPConfig) BuildHTTPClient() *http.Client {
	return &http.Client{
		Transport: h.BuildTransport(nil),
		Timeout:   h.ClientTimeout,
	}
}

// BuildTransport builds the instrumented transport used by [HTTPConfig.BuildHTTPClient].
// If wrap is non-nil, it wraps the base transport inside the otelhttp layer,
// so the wrapper sees each request after otelhttp has recorded it.
func (h HTTPConfig) BuildTransport(wrap func(http.RoundTripper) http.RoundTripper) http.RoundTripper {
	t := CreateDefaultHTTPTransport()
	t.MaxIdleConnsPerHost = h.MaxIdleConnsPerHost

	var base http.RoundTripper = t
	if wrap != nil {
		base = wrap(base)
	}

	return &labelerTransport{base: otelhttp.NewTransport(base)}
}

type labelerTransport struct {
	base http.RoundTripper
}

func (lt *labelerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	labeler := &otelhttp.Labeler{}
	labeler.Add(attribute.String("path", r.URL.Path))
	return lt.base.RoundTrip(r.WithContext(otelhttp.ContextWithLabeler(r.Context(), labeler)))
}

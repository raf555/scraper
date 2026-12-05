package server

import (
	"time"
)

type HTTPServerConfiguration interface {
	Config() HTTPServerConfig
}

type HTTPServerConfig struct {
	HTTPServerPort string   `env:"HTTP_SERVER_PORT,default=8888"`
	TrustedProxies []string `env:"HTTP_TRUSTED_PROXIES,default=10.42.0.0/16,10.43.0.0/16"`
	CORSConfig     CORSConfig
}

func (h HTTPServerConfig) Config() HTTPServerConfig {
	return h
}

type CORSConfig struct {
	Enable         bool     `env:"CORS_ENABLE"`
	AllowedHeaders []string `env:"CORS_ALLOWED_HEADERS"`
	AllowedOrigin  []string `env:"CORS_ALLOWED_ORIGINS"`
}

type HTTPServerDynamicConfiguration interface {
	Config() HTTPServerDynamicConfig
}

type HTTPServerDynamicConfig struct {
	EnableProtocolLogAttr     bool          `env:"HTTP_SERVER_ENABLE_PROTOCOL_LOG_ATTRIBUTES"`
	ShutdownDrainDelay        time.Duration `env:"HTTP_SERVER_SHUTDOWN_DRAIN_DELAY,default=2s"`
	EnableRequestDebugLogAttr bool          `env:"HTTP_SERVER_ENABLE_REQUEST_DEBUG_LOG_ATTRIBUTES"`
}

func (h HTTPServerDynamicConfig) Config() HTTPServerDynamicConfig {
	return h
}

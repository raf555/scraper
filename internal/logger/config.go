package logger

import (
	"log/slog"
	"os"

	"github.com/raf555/salome/melt/log"
)

type Config struct {
	LogLevel slog.Level `env:"LOG_LEVEL,default=debug"`
}

func New(config Config) *slog.Logger {
	sl := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		AddSource: false,
		Level:     config.LogLevel,
	})

	handler := log.WithOtelHandler(sl)
	handler = log.WithFormatter(handler, log.DurationToStringAttrFormatter())

	return log.New(handler)
}

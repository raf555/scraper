package job_test

import (
	"context"
	"testing"
	"time"

	"github.com/raf555/scraper/pkg/job"
	"github.com/raf555/salome/config/v1"
)

// TestConfigLoads checks that a domain config embedding job.Config and job.Retry with a prefix loads and validates
// through salome, the way the app loads every config.
func TestConfigLoads(t *testing.T) {
	t.Parallel()

	type sweeperConfig struct {
		Job   job.Config `env:",prefix=SWEEPER_JOB_"`
		Retry job.Retry  `env:",prefix=SWEEPER_JOB_RETRY_"`
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    sweeperConfig
		wantErr bool
	}{
		{
			name: "periodic with retry",
			env: map[string]string{
				"SWEEPER_JOB_MODE":               "periodic",
				"SWEEPER_JOB_INTERVAL":           "1m",
				"SWEEPER_JOB_RETRY_MAX_ATTEMPTS": "3",
				"SWEEPER_JOB_RETRY_MAX_DELAY":    "5s",
			},
			want: sweeperConfig{
				Job: job.Config{
					Mode:     job.ModePeriodic,
					Interval: time.Minute,
				},
				Retry: job.Retry{
					MaxAttempts: 3,
					MaxDelay:    5 * time.Second,
				},
			},
		},
		{
			name: "once needs no interval",
			env: map[string]string{
				"SWEEPER_JOB_MODE": "once",
			},
			want: sweeperConfig{
				Job: job.Config{
					Mode: job.ModeOnce,
				},
			},
		},
		{
			name: "periodic without an interval",
			env: map[string]string{
				"SWEEPER_JOB_MODE": "periodic",
			},
			wantErr: true,
		},
		{
			name:    "no mode",
			env:     map[string]string{},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := config.LoadConfigTo[sweeperConfig](mapProvider(tt.env))
			if (err != nil) != tt.wantErr {
				t.Fatalf("LoadConfigTo() error = %v, want error %v", err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("LoadConfigTo() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// mapProvider is a config.Provider over a fixed map.
type mapProvider map[string]string

func (p mapProvider) Config(context.Context) (map[string]string, error) {
	return p, nil
}

func (p mapProvider) FetchConfig(context.Context) (map[string]string, error) {
	return p, nil
}

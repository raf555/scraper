package redis_test

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/raf555/scraper/pkg/redis"
)

// TestConnectClientName checks that Connect names its connections after the container, unless the URI names them.
func TestConnectClientName(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  string
	}{
		{
			name: "container name",
			want: "hello-worker",
		},
		{
			name:  "client_name in the uri",
			query: "?client_name=from-uri",
			want:  "from-uri",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CONTAINER_NAME", "hello-worker")
			server := miniredis.RunT(t)

			client, err := redis.Connect(t.Context(), redis.Config{
				URI: "redis://" + server.Addr() + tt.query,
			})
			if err != nil {
				t.Fatalf("Connect() error = %v", err)
			}
			t.Cleanup(func() {
				_ = client.Close() // nothing to do about it at test end
			})

			got, err := client.ClientGetName(t.Context()).Result()
			if err != nil || got != tt.want {
				t.Errorf("CLIENT GETNAME = %q, err %v, want %q", got, err, tt.want)
			}
		})
	}
}

package pod_test

import (
	"strings"
	"testing"

	"github.com/raf555/scraper/pkg/pod"
)

func TestContainerName(t *testing.T) {
	t.Run("from the deployment's env", func(t *testing.T) {
		t.Setenv("CONTAINER_NAME", "hello-worker")
		if got := pod.ContainerName(); got != "hello-worker" {
			t.Errorf("ContainerName() = %q, want hello-worker", got)
		}
	})

	t.Run("local fallback", func(t *testing.T) {
		t.Setenv("CONTAINER_NAME", "")
		if got := pod.ContainerName(); !strings.HasPrefix(got, "local-") {
			t.Errorf("ContainerName() = %q, want local-<user>", got)
		}
	})
}

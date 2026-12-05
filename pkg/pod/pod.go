// Package pod tells which workload the process runs as.
package pod

import (
	"os"
	"os/user"
)

const (
	containerNameEnvKey = "CONTAINER_NAME"
	defaultUserName     = "user-not-found"
)

// ContainerName returns the container name the deployment sets in CONTAINER_NAME, e.g. "hello-api" or
// "hello-worker". Without it, locally, it returns "local-<os user>". The datastore packages name their connections
// with it, so the server shows which workload holds each one.
func ContainerName() string {
	if name, ok := os.LookupEnv(containerNameEnvKey); ok && name != "" {
		return name
	}

	return "local-" + osUsername()
}

func osUsername() string {
	u, err := user.Current()
	if err != nil {
		return defaultUserName
	}
	return u.Username
}

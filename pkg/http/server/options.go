package server

import "strings"

type RegisterOptions struct {
	ignoreLogsPaths           map[string]bool
	ignoreMetricsPaths        map[string]bool
	ignoreLogsPathPrefixes    []string
	ignoreMetricsPathPrefixes []string
}

func (r *RegisterOptions) AddIgnoreLogExactPaths(paths ...string) {
	for _, path := range paths {
		r.ignoreLogsPaths[path] = true
	}
}

func (r *RegisterOptions) AddIgnoreMetricExactPaths(paths ...string) {
	for _, path := range paths {
		r.ignoreMetricsPaths[path] = true
	}
}

func (r *RegisterOptions) AddIgnoreLogPathPrefixes(prefixes ...string) {
	r.ignoreLogsPathPrefixes = append(r.ignoreLogsPathPrefixes, prefixes...)
}

func (r *RegisterOptions) AddIgnoreMetricPathPrefixes(prefixes ...string) {
	r.ignoreMetricsPathPrefixes = append(r.ignoreMetricsPathPrefixes, prefixes...)
}

func (r *RegisterOptions) shouldIgnoreLogs(path string) bool {
	if r.ignoreLogsPaths[path] {
		return true
	}
	for _, prefix := range r.ignoreLogsPathPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func (r *RegisterOptions) shouldIgnoreMetrics(path string) bool {
	if r.ignoreMetricsPaths[path] {
		return true
	}
	for _, prefix := range r.ignoreMetricsPathPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

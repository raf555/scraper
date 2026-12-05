package client

import "net/http"

func CreateDefaultHTTPTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	return transport
}

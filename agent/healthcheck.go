package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// agentHealthcheck probes the local /healthz endpoint; used by the container
// healthcheck in the distroless image where no shell or curl exists.
func agentHealthcheck() int {
	addr := strings.TrimSpace(os.Getenv("AGENT_ADDR"))
	if addr == "" {
		addr = "0.0.0.0:8000"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		host, port = "127.0.0.1", "8000"
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return 0
	}
	return 1
}

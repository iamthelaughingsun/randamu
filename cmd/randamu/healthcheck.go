package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// healthcheck is the distroless-compatible container probe: it calls the
// local /healthz endpoint and exits 0 on 200, 1 otherwise.
func healthcheck() int {
	addr := strings.TrimSpace(os.Getenv("RANDAMU_ADDR"))
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 1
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

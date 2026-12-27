package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// sandboxClient talks to the isolated sandbox container's /exec endpoint.
type sandboxClient struct {
	url    string
	client *http.Client
}

func newSandboxClient(url string) *sandboxClient {
	return &sandboxClient{url: url, client: &http.Client{}}
}

type sandboxFile struct {
	Name       string `json:"name"`
	ContentB64 string `json:"content_b64"`
}

type sandboxRequest struct {
	Command  string        `json:"command"`
	Files    []sandboxFile `json:"files"`
	TimeoutS int           `json:"timeout_s"`
}

type sandboxResponse struct {
	ExitCode   int           `json:"exit_code"`
	Stdout     string        `json:"stdout"`
	Stderr     string        `json:"stderr"`
	TimedOut   bool          `json:"timed_out"`
	Files      []sandboxFile `json:"files"`
	DurationMS int           `json:"duration_ms"`
}

func (c *sandboxClient) Exec(ctx context.Context, command string, timeoutS int, files []sandboxFile) (sandboxResponse, error) {
	var out sandboxResponse
	if files == nil {
		files = []sandboxFile{}
	}
	body, err := json.Marshal(sandboxRequest{Command: command, Files: files, TimeoutS: timeoutS})
	if err != nil {
		return out, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutS+20)*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.url+"/exec", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("sandbox status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("sandbox invalid response")
	}
	return out, nil
}

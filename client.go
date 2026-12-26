package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type APIClient struct {
	Server     string
	Token      string
	HTTPClient *http.Client
}

func newAPIClient(server, token string, timeout time.Duration) *APIClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &APIClient{
		Server: normalizeServerURL(server),
		Token:  strings.TrimSpace(token),
		HTTPClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (c *APIClient) applyAuthHeaders(req *http.Request) {
	if c.Token == "" {
		return
	}
	// API Token uses X-API-Token (highest priority on backend) while JWT uses Authorization: Bearer.
	// Heuristic: JWT always has 3 dot-separated base64url segments starting with "eyJ".
	if strings.Count(c.Token, ".") == 2 && strings.HasPrefix(c.Token, "eyJ") {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	} else {
		req.Header.Set("X-API-Token", c.Token)
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
}

func (c *APIClient) doJSON(method, endpoint string, query url.Values, body any, out any) ([]byte, error) {
	fullURL := c.Server + endpoint
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(raw)
	}

	req, err := http.NewRequest(method, fullURL, reqBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "evdl-cli/"+cliVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.applyAuthHeaders(req)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("网络请求失败 (%s): %w", fullURL, err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := extractErrorDetail(respBytes)
		if detail != "" {
			return respBytes, fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
		}
		return respBytes, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}

	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return respBytes, fmt.Errorf("响应解析失败: %w", err)
		}
	}
	return respBytes, nil
}

func (c *APIClient) downloadFile(endpoint string, query url.Values, destPath string, showProgress bool) (int64, error) {
	return c.streamToFile(http.MethodGet, endpoint, query, nil, destPath, showProgress)
}

func (c *APIClient) downloadFilePost(endpoint string, body any, destPath string, showProgress bool) (int64, error) {
	return c.streamToFile(http.MethodPost, endpoint, nil, body, destPath, showProgress)
}

func (c *APIClient) streamToFile(method, endpoint string, query url.Values, body any, destPath string, showProgress bool) (int64, error) {
	fullURL := c.Server + endpoint
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var reqBody io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reqBody = bytes.NewReader(raw)
	}

	// No short timeout for large media downloads
	client := &http.Client{Timeout: 0}
	req, err := http.NewRequest(method, fullURL, reqBody)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "evdl-cli/"+cliVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.applyAuthHeaders(req)

	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("下载请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		detail := extractErrorDetail(errBytes)
		if detail != "" {
			return 0, fmt.Errorf("HTTP %d: %s", resp.StatusCode, detail)
		}
		return 0, fmt.Errorf("HTTP %d: 拉取文件失败", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return 0, err
	}
	tmpPath := destPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return 0, err
	}

	var written int64
	total := resp.ContentLength
	buf := make([]byte, 64*1024)
	lastPrint := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			nw, writeErr := f.Write(buf[:n])
			if writeErr != nil {
				f.Close()
				os.Remove(tmpPath)
				return written, writeErr
			}
			written += int64(nw)
			if showProgress && time.Since(lastPrint) >= 250*time.Millisecond {
				if total > 0 {
					pct := float64(written) * 100 / float64(total)
					fmt.Fprintf(os.Stderr, "\r拉取中: %s / %s (%.1f%%)   ", formatBytes(written), formatBytes(total), pct)
				} else {
					fmt.Fprintf(os.Stderr, "\r拉取中: %s   ", formatBytes(written))
				}
				lastPrint = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close()
			os.Remove(tmpPath)
			return written, readErr
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmpPath)
		return written, err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		os.Remove(tmpPath)
		return written, err
	}
	if showProgress {
		fmt.Fprintf(os.Stderr, "\r拉取完成: %s -> %s                    \n", formatBytes(written), destPath)
	}
	return written, nil
}

func extractErrorDetail(raw []byte) string {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	for _, key := range []string{"detail", "error", "message"} {
		if v, ok := m[key]; ok && v != nil {
			s := strings.TrimSpace(fmt.Sprintf("%v", v))
			if s != "" {
				return s
			}
		}
	}
	return ""
}

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultNodeName = "default"
	configDirName   = ".easy-vdl"
	configFileName  = "config.json"
)

type NodeConfig struct {
	Server    string `json:"server"`
	Token     string `json:"token"`
	AuthType  string `json:"auth_type,omitempty"`  // "api_token" or "jwt"
	TokenName string `json:"token_name,omitempty"` // e.g. "cli-MacBook"
	Username  string `json:"username,omitempty"`
}

type CLIConfig struct {
	ActiveNode string                `json:"active_node"`
	Nodes      map[string]NodeConfig `json:"nodes"`
}

func getConfigPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("EVDL_CONFIG")); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, configDirName, configFileName), nil
}

func loadConfig() (*CLIConfig, error) {
	cfg := &CLIConfig{
		ActiveNode: defaultNodeName,
		Nodes:      map[string]NodeConfig{},
	}
	path, err := getConfigPath()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("配置文件解析失败 (%s): %w", path, err)
	}
	if cfg.Nodes == nil {
		cfg.Nodes = map[string]NodeConfig{}
	}
	if cfg.ActiveNode == "" {
		cfg.ActiveNode = defaultNodeName
	}
	return cfg, nil
}

func saveConfig(cfg *CLIConfig) error {
	path, err := getConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func normalizeServerURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "http://" + s
	}
	return strings.TrimRight(s, "/")
}

// resolveConnection resolves server + token with precedence:
// CLI flags > env vars (EVDL_SERVER / EVDL_TOKEN) > ~/.easy-vdl/config.json.
func resolveConnection(opts GlobalOptions) (string, string, string, error) {
	cfg, err := loadConfig()
	if err != nil {
		return "", "", "", err
	}

	nodeName := strings.TrimSpace(opts.Node)
	if nodeName == "" {
		nodeName = strings.TrimSpace(os.Getenv("EVDL_NODE"))
	}
	if nodeName == "" {
		nodeName = cfg.ActiveNode
	}

	var node NodeConfig
	if n, ok := cfg.Nodes[nodeName]; ok {
		node = n
	}

	server := normalizeServerURL(opts.Server)
	if server == "" {
		server = normalizeServerURL(os.Getenv("EVDL_SERVER"))
	}
	if server == "" {
		server = normalizeServerURL(node.Server)
	}

	token := strings.TrimSpace(opts.Token)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("EVDL_TOKEN"))
	}
	if token == "" {
		token = strings.TrimSpace(node.Token)
	}

	if server == "" {
		return "", "", nodeName, errors.New("未配置 Easy-VDL 服务器地址，请先执行: evdl login --server http://<IP>:5858 --token <TOKEN>")
	}
	if token == "" {
		return "", "", nodeName, errors.New("未配置认证凭证，请先执行: evdl login")
	}
	return server, token, nodeName, nil
}

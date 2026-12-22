package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	defaultCLIDownloadBase = "https://easy.921217.xyz/downloads/easy_vdl/cli"
	updateCheckTTL         = 24 * time.Hour
	updateCacheFileName    = "update_check.json"
)

type LatestManifest struct {
	Version     string            `json:"version"`
	Commit      string            `json:"commit"`
	ReleaseTime string            `json:"release_time"`
	Notes       string            `json:"notes,omitempty"`
	SHA256      map[string]string `json:"sha256,omitempty"`
}

type UpdateCheckCache struct {
	CheckedAt     int64  `json:"checked_at"`
	LatestVersion string `json:"latest_version"`
	ReleaseTime   string `json:"release_time,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

type UpdateInfo struct {
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	UpgradeCmd string `json:"upgrade_cmd"`
	Notes      string `json:"notes,omitempty"`
}

func getCLIDownloadBase() string {
	if base := strings.TrimSpace(os.Getenv("EVDL_DOWNLOAD_BASE")); base != "" {
		return strings.TrimRight(base, "/")
	}
	return defaultCLIDownloadBase
}

func getUpdateCachePath() (string, error) {
	cfgPath, err := getConfigPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(cfgPath), updateCacheFileName), nil
}

func loadUpdateCache() (*UpdateCheckCache, error) {
	p, err := getUpdateCachePath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var c UpdateCheckCache
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func saveUpdateCache(c *UpdateCheckCache) {
	p, err := getUpdateCachePath()
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, append(data, '\n'), 0o600)
}

func fetchLatestManifest(timeout time.Duration) (*LatestManifest, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, getCLIDownloadBase()+"/latest.json", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "evdl-cli/"+cliVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("获取版本清单失败: HTTP %d", resp.StatusCode)
	}
	var m LatestManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	if strings.TrimSpace(m.Version) == "" {
		return nil, errors.New("版本清单缺少 version 字段")
	}
	return &m, nil
}

func getCachedUpdateInfo() *UpdateInfo {
	c, err := loadUpdateCache()
	if err != nil || c == nil || c.LatestVersion == "" {
		return nil
	}
	if compareSemver(c.LatestVersion, cliVersion) > 0 {
		return &UpdateInfo{
			Current:    cliVersion,
			Latest:     c.LatestVersion,
			UpgradeCmd: "evdl upgrade",
			Notes:      c.Notes,
		}
	}
	return nil
}

// startBackgroundUpdateCheck performs a zero-latency 24h-cached version check.
// It NEVER auto-upgrades; it only surfaces a single stderr notice when a newer version exists.
func startBackgroundUpdateCheck(subcmd string) <-chan *UpdateInfo {
	ch := make(chan *UpdateInfo, 1)
	if os.Getenv("EVDL_NO_UPDATE_CHECK") == "1" {
		ch <- nil
		return ch
	}
	switch subcmd {
	case "", "help", "-h", "--help", "upgrade", "update", "version", "-v", "--version":
		ch <- nil
		return ch
	}

	if c, err := loadUpdateCache(); err == nil && c != nil {
		if time.Since(time.Unix(c.CheckedAt, 0)) < updateCheckTTL {
			if compareSemver(c.LatestVersion, cliVersion) > 0 {
				ch <- &UpdateInfo{
					Current:    cliVersion,
					Latest:     c.LatestVersion,
					UpgradeCmd: "evdl upgrade",
					Notes:      c.Notes,
				}
			} else {
				ch <- nil
			}
			return ch
		}
	}

	go func() {
		m, err := fetchLatestManifest(1500 * time.Millisecond)
		if err != nil {
			ch <- nil
			return
		}
		saveUpdateCache(&UpdateCheckCache{
			CheckedAt:     time.Now().Unix(),
			LatestVersion: m.Version,
			ReleaseTime:   m.ReleaseTime,
			Notes:         m.Notes,
		})
		if compareSemver(m.Version, cliVersion) > 0 {
			ch <- &UpdateInfo{
				Current:    cliVersion,
				Latest:     m.Version,
				UpgradeCmd: "evdl upgrade",
				Notes:      m.Notes,
			}
			return
		}
		ch <- nil
	}()
	return ch
}

// finishUpdateNotice prints a single stderr line (never touches stdout JSON) if a newer version is available.
func finishUpdateNotice(ch <-chan *UpdateInfo) {
	if ch == nil {
		return
	}
	var info *UpdateInfo
	select {
	case info = <-ch:
	case <-time.After(150 * time.Millisecond):
		return
	}
	if info == nil {
		return
	}
	fmt.Fprintf(os.Stderr, "[evdl] 发现新版本 v%s（当前 v%s），可运行 %s 一键升级\n",
		strings.TrimPrefix(info.Latest, "v"),
		strings.TrimPrefix(info.Current, "v"),
		info.UpgradeCmd,
	)
}

func cmdUpgrade(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	checkOnly := fs.Bool("check", false, "仅检查是否有新版本，不执行下载替换")
	force := fs.Bool("force", false, "即使当前已是最新版也强制重新安装")
	jsonOut := fs.Bool("json", opts.JSON, "以 JSON 格式输出结果")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	manifest, err := fetchLatestManifest(15 * time.Second)
	if err != nil {
		return err
	}
	saveUpdateCache(&UpdateCheckCache{
		CheckedAt:     time.Now().Unix(),
		LatestVersion: manifest.Version,
		ReleaseTime:   manifest.ReleaseTime,
		Notes:         manifest.Notes,
	})

	hasUpdate := compareSemver(manifest.Version, cliVersion) > 0
	if *checkOnly || (!hasUpdate && !*force) {
		res := map[string]any{
			"ok":           true,
			"current":      cliVersion,
			"latest":       manifest.Version,
			"has_update":   hasUpdate,
			"upgraded":     false,
			"release_time": manifest.ReleaseTime,
			"notes":        manifest.Notes,
		}
		if opts.JSON {
			return printJSON(res)
		}
		if hasUpdate {
			fmt.Printf("发现新版本: v%s（当前 v%s）\n运行 evdl upgrade 即可一键升级。\n",
				strings.TrimPrefix(manifest.Version, "v"),
				strings.TrimPrefix(cliVersion, "v"),
			)
		} else {
			fmt.Printf("当前已是最新版本: v%s (%s)\n", strings.TrimPrefix(cliVersion, "v"), cliCommit)
		}
		return nil
	}

	binName := fmt.Sprintf("evdl-%s-%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binURL := getCLIDownloadBase() + "/" + binName

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位当前可执行文件路径: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	if !opts.JSON {
		fmt.Fprintf(os.Stderr, "正在下载 %s (v%s)...\n", binName, strings.TrimPrefix(manifest.Version, "v"))
	}

	client := &http.Client{Timeout: 120 * time.Second}
	req, err := http.NewRequest(http.MethodGet, binURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "evdl-cli/"+cliVersion)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败: HTTP %d (%s)", resp.StatusCode, binURL)
	}

	tmpPath := execPath + ".upgrade.tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return fmt.Errorf("无法写入目标目录 (%s)，请检查写权限: %w", filepath.Dir(execPath), err)
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("写入临时文件失败: %w", copyErr)
	}
	if closeErr != nil {
		os.Remove(tmpPath)
		return closeErr
	}

	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA := strings.TrimSpace(manifest.SHA256[binName]); expectedSHA != "" && !strings.EqualFold(actualSHA, expectedSHA) {
		os.Remove(tmpPath)
		return fmt.Errorf("SHA-256 校验失败: 期望 %s，实际 %s", expectedSHA, actualSHA)
	}

	if err := os.Chmod(tmpPath, 0o755); err != nil {
		os.Remove(tmpPath)
		return err
	}

	// Atomic self-replacement (Windows requires moving running .exe aside first)
	if runtime.GOOS == "windows" {
		oldPath := execPath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(execPath, oldPath); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("替换旧程序失败: %w", err)
		}
		if err := os.Rename(tmpPath, execPath); err != nil {
			_ = os.Rename(oldPath, execPath)
			os.Remove(tmpPath)
			return fmt.Errorf("写入新程序失败: %w", err)
		}
		_ = os.Remove(oldPath)
	} else {
		if err := os.Rename(tmpPath, execPath); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("替换程序失败: %w", err)
		}
	}

	res := map[string]any{
		"ok":         true,
		"previous":   cliVersion,
		"version":    manifest.Version,
		"upgraded":   true,
		"bytes":      written,
		"sha256":     actualSHA,
		"binary":     execPath,
	}
	if opts.JSON {
		return printJSON(res)
	}
	fmt.Printf("升级完成: v%s -> v%s (%s, %s)\n",
		strings.TrimPrefix(cliVersion, "v"),
		strings.TrimPrefix(manifest.Version, "v"),
		formatBytes(written),
		execPath,
	)
	return nil
}

func compareSemver(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] > pb[i] {
			return 1
		}
		if pa[i] < pb[i] {
			return -1
		}
	}
	return 0
}

func parseSemverParts(s string) [3]int {
	s = strings.TrimSpace(strings.TrimPrefix(s, "v"))
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}

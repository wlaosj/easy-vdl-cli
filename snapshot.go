package main

import (
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// parseTimeSeconds parses "12.5", "01:20", or "1:05:30" into seconds.
func parseTimeSeconds(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, errors.New("时间参数为空")
	}
	if !strings.Contains(s, ":") {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || f < 0 {
			return 0, fmt.Errorf("无效秒数: %s", raw)
		}
		return f, nil
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, fmt.Errorf("无效时间格式: %s（支持 秒数 / mm:ss / hh:mm:ss）", raw)
	}
	var total float64
	for _, p := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || v < 0 {
			return 0, fmt.Errorf("无效时间格式: %s", raw)
		}
		total = total*60 + v
	}
	return total, nil
}

// resolveMediaRelativePath resolves either a task ID/short-ID, live record ID/short-ID, or explicit relative path.
func resolveMediaRelativePath(client *APIClient, idOrPrefix string, liveOnly bool, explicitFile string) (relPath string, label string, sourceKind string, err error) {
	if f := strings.TrimSpace(explicitFile); f != "" {
		f = strings.TrimPrefix(f, "/app/downloads/")
		f = strings.TrimLeft(f, "/")
		return f, filepath.Base(f), "file", nil
	}
	if strings.TrimSpace(idOrPrefix) == "" {
		return "", "", "", errors.New("请提供任务 ID、录播 ID（支持 8 位短 ID），或通过 --file 指定相对路径")
	}

	if !liveOnly {
		if task, terr := resolveTaskByIDOrPrefix(client, idOrPrefix); terr == nil && task != nil {
			fn := strings.TrimSpace(strVal(task["filename"]))
			if fn == "" {
				return "", "", "", errors.New("该下载任务尚未完成或缺少 filename")
			}
			fn = strings.TrimPrefix(fn, "/app/downloads/")
			fn = strings.TrimLeft(fn, "/")
			return fn, shortID(strVal(task["id"])), "task", nil
		}
	}

	if rec, rerr := resolveLiveRecordByID(client, idOrPrefix); rerr == nil && rec != nil {
		rawPath := firstNonEmpty(rec, "converted_path", "file_path")
		if rawPath == "" {
			return "", "", "", errors.New("该录播记录缺少可用文件路径")
		}
		fn := strings.TrimPrefix(rawPath, "/app/downloads/")
		fn = strings.TrimLeft(fn, "/")
		return fn, shortID(strVal(rec["id"])), "live_record", nil
	}

	return "", "", "", fmt.Errorf("未在下载任务或历史录播中找到 ID: %s", idOrPrefix)
}

func cmdSnapshot(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	atStr := fs.String("at", "", "指定抽帧时间点（秒数或 mm:ss / hh:mm:ss）")
	count := fs.Int("count", 1, "均匀抽帧数量（1~16）")
	grid := fs.Bool("grid", false, "将多帧合成为单张带时间戳的分镜宫格图（未设 --count 时默认 6 帧）")
	maxWidth := fs.Int("max-width", 1024, "最大宽度像素（240~1920）")
	quality := fs.Int("quality", 85, "JPEG 压缩质量（50~95）")
	liveOnly := fs.Bool("live", false, "直接从历史录播 ID 查找（默认先查下载任务再自动回退录播）")
	explicitFile := fs.String("file", "", "直接指定 NAS /app/downloads 下的相对文件路径")
	outPath := fs.String("out", ".", "输出目录或图片路径")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	idArg := ""
	if fs.NArg() > 0 {
		idArg = fs.Arg(0)
	}
	if idArg == "" && strings.TrimSpace(*explicitFile) == "" {
		return errors.New("用法: evdl snapshot <任务/录播短ID> [--at 00:05 | --count 6 --grid] [--out <目录或路径>]")
	}

	nCount := *count
	if *grid && nCount <= 1 && strings.TrimSpace(*atStr) == "" {
		nCount = 6
	}

	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 120*time.Second)

	relPath, label, sourceKind, err := resolveMediaRelativePath(client, idArg, *liveOnly, *explicitFile)
	if err != nil {
		return err
	}

	q := url.Values{
		"filename":  {relPath},
		"count":     {strconv.Itoa(nCount)},
		"grid":      {strconv.FormatBool(*grid)},
		"max_width": {strconv.Itoa(*maxWidth)},
		"quality":   {strconv.Itoa(*quality)},
	}
	if strings.TrimSpace(*atStr) != "" {
		sec, err := parseTimeSeconds(*atStr)
		if err != nil {
			return err
		}
		q.Set("at", fmt.Sprintf("%.3f", sec))
		nCount = 1
		q.Set("count", "1")
	}

	// Single image or storyboard grid -> direct JPEG download
	if *grid || nCount <= 1 {
		q.Set("format", "image")
		suffix := "frame.jpg"
		if *grid {
			suffix = fmt.Sprintf("grid_%d.jpg", nCount)
		}
		defaultName := fmt.Sprintf("snap_%s_%s", sanitizeFileToken(label), suffix)
		dest := resolveDestPath(*outPath, defaultName)
		size, err := client.downloadFile("/api/video/snapshot", q, dest, !opts.JSON)
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{
				"ok":         true,
				"source":     sourceKind,
				"filename":   relPath,
				"grid":       *grid,
				"count":      nCount,
				"files":      []string{dest},
				"local_path": dest,
				"bytes":      size,
			})
		}
		fmt.Printf("抽帧完成: %s (%s)\n", dest, formatBytes(size))
		return nil
	}

	// Multiple separate frames -> single JSON request carrying base64 frames
	q.Set("format", "json")
	var resp struct {
		Success    bool      `json:"success"`
		Duration   float64   `json:"duration"`
		Width      int       `json:"width"`
		Height     int       `json:"height"`
		Count      int       `json:"count"`
		Timestamps []float64 `json:"timestamps"`
		Frames     []struct {
			Index          int     `json:"index"`
			Timestamp      float64 `json:"timestamp"`
			TimestampLabel string  `json:"timestamp_label"`
			Bytes          int     `json:"bytes"`
			DataBase64     string  `json:"data_base64"`
		} `json:"frames"`
	}
	if _, err := client.doJSON(http.MethodGet, "/api/video/snapshot", q, nil, &resp); err != nil {
		return err
	}

	outDir := strings.TrimSpace(*outPath)
	if outDir == "" {
		outDir = "."
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}

	savedFiles := make([]string, 0, len(resp.Frames))
	var totalBytes int64
	for _, fr := range resp.Frames {
		raw, err := base64.StdEncoding.DecodeString(fr.DataBase64)
		if err != nil {
			return fmt.Errorf("解码第 %d 帧失败: %w", fr.Index, err)
		}
		tsSafe := strings.ReplaceAll(fr.TimestampLabel, ":", "m") + "s"
		fname := fmt.Sprintf("snap_%s_%02d_%s.jpg", sanitizeFileToken(label), fr.Index, tsSafe)
		dest := filepath.Join(outDir, fname)
		if err := os.WriteFile(dest, raw, 0o644); err != nil {
			return err
		}
		savedFiles = append(savedFiles, dest)
		totalBytes += int64(len(raw))
	}

	if opts.JSON {
		return printJSON(map[string]any{
			"ok":          true,
			"source":      sourceKind,
			"filename":    relPath,
			"duration":    resp.Duration,
			"width":       resp.Width,
			"height":      resp.Height,
			"count":       len(savedFiles),
			"timestamps":  resp.Timestamps,
			"files":       savedFiles,
			"total_bytes": totalBytes,
		})
	}
	fmt.Printf("抽帧完成: 共 %d 张 (%s, 视频时长 %s)\n", len(savedFiles), formatBytes(totalBytes), formatDurationAny(resp.Duration))
	for _, f := range savedFiles {
		fmt.Printf("  %s\n", f)
	}
	return nil
}

func cmdStreamURL(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("stream-url", flag.ContinueOnError)
	quality := fs.String("quality", "original", "画质: original | 720p | 480p | 360p")
	liveOnly := fs.Bool("live", false, "直接从历史录播 ID 查找")
	explicitFile := fs.String("file", "", "直接指定相对文件路径")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	idArg := ""
	if fs.NArg() > 0 {
		idArg = fs.Arg(0)
	}
	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 20*time.Second)
	relPath, _, sourceKind, err := resolveMediaRelativePath(client, idArg, *liveOnly, *explicitFile)
	if err != nil {
		return err
	}

	q := url.Values{
		"filename": {relPath},
		"quality":  {*quality},
	}
	streamURL := client.Server + "/api/video/stream?" + q.Encode()
	res := map[string]any{
		"ok":          true,
		"source":      sourceKind,
		"filename":    relPath,
		"quality":     *quality,
		"stream_url":  streamURL,
		"auth_header": "X-API-Token",
	}
	if opts.JSON {
		return printJSON(res)
	}
	fmt.Printf("流媒体地址: %s\n", streamURL)
	fmt.Printf("认证请求头: X-API-Token: <已配置 Token>\n")
	return nil
}

func resolveDestPath(outPath, defaultName string) string {
	dest := strings.TrimSpace(outPath)
	if dest == "" {
		dest = "."
	}
	if info, err := os.Stat(dest); err == nil && info.IsDir() {
		return filepath.Join(dest, defaultName)
	}
	if strings.HasSuffix(dest, string(os.PathSeparator)) || dest == "." {
		return filepath.Join(dest, defaultName)
	}
	return dest
}

func sanitizeFileToken(s string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", " ", "_", ":", "_")
	out := r.Replace(strings.TrimSpace(s))
	if out == "" {
		return "media"
	}
	return out
}

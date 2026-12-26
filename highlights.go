package main

import (
	"archive/zip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func cmdHighlights(opts GlobalOptions, args []string) error {
	if len(args) == 0 || isHelpArg(args[0]) {
		printHighlightsUsage()
		return nil
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "streamers", "ls":
		return cmdHighlightsStreamers(opts, rest)
	case "records", "recs":
		return cmdHighlightsRecords(opts, rest)
	case "analyze", "run":
		return cmdHighlightsAnalyze(opts, rest)
	case "status", "stat":
		return cmdHighlightsStatus(opts, rest)
	case "cancel", "stop":
		return cmdHighlightsCancel(opts, rest)
	case "segments", "segs", "list":
		return cmdHighlightsSegments(opts, rest)
	case "export":
		return cmdHighlightsExport(opts, rest)
	case "pull", "bundle":
		return cmdHighlightsPull(opts, rest)
	default:
		return fmt.Errorf("未知 highlights 子命令: %s（运行 evdl highlights --help 查看用法）", sub)
	}
}

func printHighlightsUsage() {
	fmt.Println(`evdl highlights - 直播录播 AI 高光切片（永久高级版专享，仅支持带弹幕的录播）

子命令:
  streamers [--sort recent|danmu|count]  列出拥有可分析录播的主播（含弹幕总量）
  records <sub_id|主播名> [--sort …]     列出某主播的可分析录播（含弹幕大小与分析状态）
  analyze <record_id> [选项]             提交异步 AI 高光分析（--watch 实时跟踪进度）
  status <record_id>                     查询某条录播的最新分析任务状态
  cancel <record_id>                     取消正在进行的分析任务
  segments <record_id>                   查看 AI 产出的高光片段评分、起止时间、标题与摘要
  export <record_id> [选项]              导出切片 MP4（--ids id1,id2 或 --top N，可选 --story）
  pull <record_id> [选项]                导出并拉回高光成片 ZIP（--extract 自动解压出 MP4）

常用示例:
  evdl highlights streamers --sort danmu --json
  evdl highlights records "大司马" --sort danmu --json
  evdl highlights analyze <record_id> --type high_energy --max 5 --max-sec 35 --watch
  evdl highlights segments <record_id> --json
  evdl highlights pull <record_id> --top 3 --max-sec 35 --burn --extract --out ~/Desktop --json
  evdl highlights pull <record_id> --ids <seg_id> --range 930:960 --extract --out ~/Desktop`)
}

func highlightsClient(opts GlobalOptions, timeout time.Duration) (*APIClient, error) {
	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return nil, err
	}
	return newAPIClient(server, token, timeout), nil
}

func resolveHighlightStreamerID(client *APIClient, query string) (string, string, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", "", fmt.Errorf("请提供主播 ID 或昵称")
	}
	var resp struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if _, err := client.doJSON("GET", "/api/live/highlights/eligible-streamers", nil, nil, &resp); err != nil {
		return "", "", err
	}
	ql := strings.ToLower(q)
	for _, s := range resp.Data {
		id := strVal(s["id"])
		name := strVal(s["anchor_name"])
		if id == q || strings.HasPrefix(strings.ToLower(id), ql) || strings.ToLower(name) == ql {
			return id, name, nil
		}
	}
	for _, s := range resp.Data {
		name := strVal(s["anchor_name"])
		if strings.Contains(strings.ToLower(name), ql) {
			return strVal(s["id"]), name, nil
		}
	}
	return "", "", fmt.Errorf("未找到拥有可分析录播的主播: %s（可先运行 evdl highlights streamers 查看）", q)
}

func resolveHighlightRecordID(client *APIClient, idOrPrefix string) (string, error) {
	q := strings.TrimSpace(idOrPrefix)
	if q == "" {
		return "", fmt.Errorf("请提供 record_id（支持完整 UUID 或 8 位短 ID）")
	}
	if len(q) >= 32 {
		return q, nil
	}
	rec, err := resolveLiveRecordByID(client, q)
	if err == nil && rec != nil {
		if id := strVal(rec["id"]); id != "" {
			return id, nil
		}
	}
	// Fallback: search eligible streamers' records by prefix
	var sResp struct {
		Data []map[string]any `json:"data"`
	}
	if _, sErr := client.doJSON("GET", "/api/live/highlights/eligible-streamers", nil, nil, &sResp); sErr == nil {
		ql := strings.ToLower(q)
		for _, s := range sResp.Data {
			var rResp struct {
				Data []map[string]any `json:"data"`
			}
			if _, rErr := client.doJSON("GET", "/api/live/highlights/eligible-records/"+strVal(s["id"]), nil, nil, &rResp); rErr == nil {
				for _, r := range rResp.Data {
					rid := strVal(r["id"])
					if strings.HasPrefix(strings.ToLower(rid), ql) {
						return rid, nil
					}
				}
			}
		}
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("未找到录播记录: %s", q)
}

func cmdHighlightsStreamers(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights streamers", flag.ContinueOnError)
	sortBy := fs.String("sort", "recent", "排序方式: recent|danmu|count")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	client, err := highlightsClient(opts, 30*time.Second)
	if err != nil {
		return err
	}
	var resp struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if _, err := client.doJSON("GET", "/api/live/highlights/eligible-streamers", nil, nil, &resp); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(*sortBy)) {
	case "", "recent":
		// Keep backend default (latest_start_time desc)
	case "danmu", "size":
		sort.SliceStable(resp.Data, func(i, j int) bool {
			return int64(floatVal(resp.Data[i]["total_danmu_size"])) > int64(floatVal(resp.Data[j]["total_danmu_size"]))
		})
	case "count", "records":
		sort.SliceStable(resp.Data, func(i, j int) bool {
			return intVal(resp.Data[i]["record_count"]) > intVal(resp.Data[j]["record_count"])
		})
	default:
		return fmt.Errorf("无效 --sort 值: %s（可选 recent|danmu|count）", *sortBy)
	}
	if opts.JSON {
		return printJSON(resp.Data)
	}
	if len(resp.Data) == 0 {
		fmt.Println("暂无拥有可分析录播（含弹幕）的主播")
		return nil
	}
	fmt.Printf("%-10s %-10s %-8s %-10s %-20s %s\n", "ID", "平台", "可分析数", "弹幕总量", "最近开播", "主播")
	for _, s := range resp.Data {
		danmuTxt := "-"
		if sz := int64(floatVal(s["total_danmu_size"])); sz > 0 {
			danmuTxt = formatBytes(sz)
		}
		fmt.Printf("%-10s %-10s %-8d %-10s %-20s %s\n",
			shortID(strVal(s["id"])),
			defaultDash(strVal(s["platform"])),
			intVal(s["record_count"]),
			danmuTxt,
			truncateRunes(strVal(s["latest_start_time"]), 19),
			defaultDash(strVal(s["anchor_name"])),
		)
	}
	return nil
}

func cmdHighlightsRecords(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights records", flag.ContinueOnError)
	sortBy := fs.String("sort", "recent", "排序方式: recent|danmu|duration")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights records <sub_id|主播名> [--sort recent|danmu|duration]")
	}

	client, err := highlightsClient(opts, 30*time.Second)
	if err != nil {
		return err
	}
	subID, anchorName, err := resolveHighlightStreamerID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	var resp struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if _, err := client.doJSON("GET", "/api/live/highlights/eligible-records/"+subID, nil, nil, &resp); err != nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(*sortBy)) {
	case "", "recent":
		// Keep backend default (start_time desc)
	case "danmu", "size":
		sort.SliceStable(resp.Data, func(i, j int) bool {
			return int64(floatVal(resp.Data[i]["danmu_size_bytes"])) > int64(floatVal(resp.Data[j]["danmu_size_bytes"]))
		})
	case "duration", "dur":
		sort.SliceStable(resp.Data, func(i, j int) bool {
			return floatVal(resp.Data[i]["duration"]) > floatVal(resp.Data[j]["duration"])
		})
	default:
		return fmt.Errorf("无效 --sort 值: %s（可选 recent|danmu|duration）", *sortBy)
	}
	if opts.JSON {
		return printJSON(map[string]any{
			"subscription_id": subID,
			"anchor_name":     anchorName,
			"records":         resp.Data,
		})
	}
	if len(resp.Data) == 0 {
		fmt.Printf("主播「%s」暂无含弹幕的可分析录播\n", anchorName)
		return nil
	}
	fmt.Printf("主播: %s (%s)\n", anchorName, shortID(subID))
	fmt.Printf("%-10s %-20s %-10s %-10s %-12s %s\n", "RECORD_ID", "开播时间", "时长", "弹幕大小", "分析状态", "文件")
	for _, r := range resp.Data {
		danmuTxt := "-"
		if sz := int64(floatVal(r["danmu_size_bytes"])); sz > 0 {
			danmuTxt = formatBytes(sz)
		}
		fmt.Printf("%-10s %-20s %-10s %-10s %-12s %s\n",
			shortID(strVal(r["id"])),
			truncateRunes(strVal(r["start_time"]), 19),
			formatDurationAny(r["duration"]),
			danmuTxt,
			defaultDash(strVal(r["highlights_status"])),
			filepath.Base(strVal(r["file_path"])),
		)
	}
	return nil
}

func cmdHighlightsAnalyze(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights analyze", flag.ContinueOnError)
	hlType := fs.String("type", "high_energy", "高光类型: high_energy|funny|controversy|teaching|emotion")
	strategy := fs.String("strategy", "hybrid", "分析策略: hybrid|rule_only|llm_required")
	modelSource := fs.String("source", "auto", "模型来源: auto|cloud|deepseek|compat|local")
	maxCand := fs.Int("max", 5, "最大候选片段数 (1-100)")
	asr := fs.Bool("asr", true, "启用候选片段 ASR 语音转写")
	noASR := fs.Bool("no-asr", false, "关闭 ASR 语音转写（更快）")
	story := fs.Bool("story", true, "启用剧情文案增强")
	noStory := fs.Bool("no-story", false, "关闭剧情文案增强")
	prePad := fs.Int("pre", 20, "切片前扩展秒数 (0-120)")
	postPad := fs.Int("post", 15, "切片后扩展秒数 (0-120)")
	delaySec := fs.Int("delay", 5, "弹幕延迟补偿秒数 (0-30)")
	maxSec := fs.Int("max-sec", 0, "预估推荐裁剪时长上限（秒，5-600，0=不限；不改写原始完整分析区间）")
	watch := fs.Bool("watch", false, "持续轮询分析进度直到完成")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights analyze <record_id> [选项]")
	}

	client, err := highlightsClient(opts, 60*time.Second)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}

	asrEnabled := *asr && !*noASR
	storyEnabled := *story && !*noStory
	l1Provider := "auto"
	l2Provider := "auto"
	if strings.TrimSpace(*modelSource) != "" && strings.ToLower(strings.TrimSpace(*modelSource)) != "auto" {
		l1Provider = strings.ToLower(strings.TrimSpace(*modelSource))
		l2Provider = l1Provider
	}
	payload := map[string]any{
		"highlight_type":                   *hlType,
		"mode":                             "offline",
		"model_source":                     *modelSource,
		"analysis_strategy":                *strategy,
		"l1_scout_config":                  map[string]any{"provider": l1Provider},
		"l2_editor_config":                 map[string]any{"provider": l2Provider},
		"story_enabled":                    storyEnabled,
		"asr_enabled":                      asrEnabled,
		"max_candidates":                   *maxCand,
		"pre_padding_seconds":              *prePad,
		"post_padding_seconds":             *postPad,
		"danmu_delay_compensation_seconds": *delaySec,
	}
	if *maxSec > 0 {
		payload["max_clip_seconds"] = *maxSec
	}

	var submitResp map[string]any
	if _, err := client.doJSON("POST", "/api/live/highlights/analyze-async/"+recordID, nil, payload, &submitResp); err != nil {
		return err
	}

	if !*watch {
		if opts.JSON {
			return printJSON(submitResp)
		}
		fmt.Printf("已提交 AI 高光分析: record=%s task=%s status=%s\n",
			shortID(recordID),
			shortID(strVal(submitResp["task_id"])),
			strVal(submitResp["status"]),
		)
		return nil
	}

	taskID := strVal(submitResp["task_id"])
	if !opts.JSON {
		fmt.Fprintf(os.Stderr, "已提交分析任务 %s，等待完成...\n", shortID(taskID))
	}
	lastMsg := ""
	for {
		var st map[string]any
		endpoint := "/api/live/highlights/analyze-task/" + taskID
		if taskID == "" {
			endpoint = "/api/live/highlights/analyze-task/latest/" + recordID
		}
		if _, err := client.doJSON("GET", endpoint, nil, nil, &st); err != nil {
			return err
		}
		status := strings.ToLower(strVal(st["status"]))
		progress := intVal(st["progress"])
		msg := strVal(st["stage_message"])
		if msg == "" {
			msg = strVal(st["message"])
		}
		if !opts.JSON {
			line := fmt.Sprintf("[%3d%%] %s %s", progress, status, msg)
			if line != lastMsg {
				fmt.Fprintf(os.Stderr, "%s\n", line)
				lastMsg = line
			}
		}
		switch status {
		case "completed", "done", "success", "succeeded":
			if opts.JSON {
				return printJSON(st)
			}
			fmt.Printf("分析完成: record=%s（运行 evdl highlights segments %s 查看结果）\n", shortID(recordID), shortID(recordID))
			return nil
		case "failed", "error", "cancelled", "canceled":
			if opts.JSON {
				_ = printJSON(st)
			}
			errMsg := firstNonEmpty(st, "error_message", "error", "message")
			return fmt.Errorf("分析任务终止 (%s): %s", status, errMsg)
		}
		time.Sleep(2 * time.Second)
	}
}

func cmdHighlightsStatus(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights status <record_id>")
	}
	client, err := highlightsClient(opts, 30*time.Second)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	var st map[string]any
	if _, err := client.doJSON("GET", "/api/live/highlights/analyze-task/latest/"+recordID, nil, nil, &st); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(st)
	}
	fmt.Printf("record=%s task=%s status=%s progress=%d%% %s\n",
		shortID(recordID),
		shortID(strVal(st["task_id"])),
		strVal(st["status"]),
		intVal(st["progress"]),
		firstNonEmpty(st, "stage_message", "message", "error_message", "error"),
	)
	return nil
}

func cmdHighlightsCancel(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights cancel", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights cancel <record_id>")
	}
	client, err := highlightsClient(opts, 30*time.Second)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	var resp map[string]any
	if _, err := client.doJSON("POST", "/api/live/highlights/analyze-task/cancel/"+recordID, nil, map[string]any{}, &resp); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(resp)
	}
	fmt.Printf("已发送取消指令: record=%s\n", shortID(recordID))
	return nil
}

func fetchHighlightSegments(client *APIClient, recordID string) (map[string]any, []map[string]any, error) {
	var resp map[string]any
	if _, err := client.doJSON("GET", "/api/live/highlights/"+recordID, nil, nil, &resp); err != nil {
		return nil, nil, err
	}
	var segs []map[string]any
	rawList, ok := resp["data"].([]any)
	if !ok || len(rawList) == 0 {
		rawList, _ = resp["segments"].([]any)
	}
	for _, item := range rawList {
		if m, ok := item.(map[string]any); ok {
			segs = append(segs, m)
		}
	}
	sort.SliceStable(segs, func(i, j int) bool {
		return floatVal(segs[i]["score"]) > floatVal(segs[j]["score"])
	})
	sort.SliceStable(segs, func(i, j int) bool {
		si := floatVal(segs[i]["global_rank_score"])
		if si <= 0 {
			si = floatVal(segs[i]["score"])
		}
		sj := floatVal(segs[j]["global_rank_score"])
		if sj <= 0 {
			sj = floatVal(segs[j]["score"])
		}
		if si != sj {
			return si > sj
		}
		return floatVal(segs[i]["heat_score"]) > floatVal(segs[j]["heat_score"])
	})
	return resp, segs, nil
}

func cmdHighlightsSegments(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights segments", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights segments <record_id>")
	}
	client, err := highlightsClient(opts, 30*time.Second)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	resp, segs, err := fetchHighlightSegments(client, recordID)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(resp)
	}
	if len(segs) == 0 {
		fmt.Println("暂无候选高光片段")
		return nil
	}
	fmt.Printf("%-10s %-6s %-15s %-6s %-6s %-18s %s\n", "SEGMENT_ID", "评分", "时间段", "音频", "已导出", "裁切策略", "标题")
	for _, s := range segs {
		exported := "否"
		if strVal(s["clip_path"]) != "" {
			exported = "是"
		}
		audioTxt := "-"
		if s["audio_energy_score"] != nil {
			audioTxt = fmt.Sprintf("%.2f", floatVal(s["audio_energy_score"]))
		}
		trimMode := "-"
		if tm, ok := s["trim_meta"].(map[string]any); ok {
			if m := strVal(tm["mode"]); m != "" {
				trimMode = m
			}
		}
		startS := int(floatVal(s["start_sec"]))
		endS := int(floatVal(s["end_sec"]))
		rangeStr := fmt.Sprintf("%02d:%02d-%02d:%02d", startS/60, startS%60, endS/60, endS%60)
		title := firstNonEmpty(s, "title", "reason", "summary")
		scoreVal := floatVal(s["global_rank_score"])
		if scoreVal <= 0 {
			scoreVal = floatVal(s["score"])
		}
		fmt.Printf("%-10s %-6.2f %-15s %-6s %-6s %-18s %s\n",
			shortID(strVal(s["id"])),
			scoreVal,
			rangeStr,
			audioTxt,
			exported,
			truncateRunes(trimMode, 18),
			truncateRunes(title, 36),
		)
	}
	return nil
}

func selectSegmentIDs(client *APIClient, recordID, idsRaw string, topN int) ([]string, []map[string]any, error) {
	_, segs, err := fetchHighlightSegments(client, recordID)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(idsRaw) != "" {
		wanted := make(map[string]bool)
		var out []string
		for _, part := range strings.Split(idsRaw, ",") {
			q := strings.TrimSpace(part)
			if q == "" {
				continue
			}
			resolved := q
			ql := strings.ToLower(q)
			for _, s := range segs {
				fullID := strVal(s["id"])
				if fullID == q || strings.HasPrefix(strings.ToLower(fullID), ql) {
					resolved = fullID
					break
				}
			}
			if !wanted[resolved] {
				wanted[resolved] = true
				out = append(out, resolved)
			}
		}
		return out, segs, nil
	}
	if topN > 0 {
		if topN > len(segs) {
			topN = len(segs)
		}
		out := make([]string, 0, topN)
		for i := 0; i < topN; i++ {
			out = append(out, strVal(segs[i]["id"]))
		}
		return out, segs, nil
	}
	out := make([]string, 0, len(segs))
	for _, s := range segs {
		out = append(out, strVal(s["id"]))
	}
	return out, segs, nil
}

func parseRangeArg(raw string) (float64, float64, error) {
	parts := strings.SplitN(strings.TrimSpace(raw), ":", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("无效 --range 格式: %s（应为 start:end 秒数，如 930:960）", raw)
	}
	startSec, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	endSec, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err1 != nil || err2 != nil || startSec < 0 || endSec <= startSec {
		return 0, 0, fmt.Errorf("无效 --range 数值: %s（需满足 0 <= start < end）", raw)
	}
	return startSec, endSec, nil
}

func cmdHighlightsExport(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights export", flag.ContinueOnError)
	idsRaw := fs.String("ids", "", "指定片段 ID，逗号分隔")
	topN := fs.Int("top", 0, "按评分导出前 N 段")
	maxSec := fs.Int("max-sec", 0, "导出时单段最大时长上限（秒，5-600，不改写原始分析窗口）")
	rangeRaw := fs.String("range", "", "精准指定单段起止秒数（如 930:960，仅限选中 1 段）")
	story := fs.Bool("story", true, "同时导出剧情素材/SRT")
	overwrite := fs.Bool("overwrite", false, "覆盖已存在的切片文件")
	burn := fs.Bool("burn", false, "额外渲染烧录弹幕与 AI 文案的独立视频（*_burned.mp4）")
	burnNoDanmu := fs.Bool("burn-no-danmu", false, "配合 --burn 时关闭弹幕烧录")
	burnNoTitle := fs.Bool("burn-no-title", false, "配合 --burn 时关闭顶部 AI 标题")
	burnNoStory := fs.Bool("burn-no-story", false, "配合 --burn 时关闭开场剧情与关键词标签")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights export <record_id> [--ids id1,id2 | --top N] [--max-sec 30] [--range start:end]")
	}
	client, err := highlightsClient(opts, 10*time.Minute)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	ids, _, err := selectSegmentIDs(client, recordID, *idsRaw, *topN)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("没有可导出的片段")
	}
	payload := map[string]any{
		"segment_ids":          ids,
		"overwrite":            *overwrite,
		"include_story_assets": *story,
	}
	if *burn {
		payload["burn_overlay"] = true
		payload["burn_danmu"] = !*burnNoDanmu
		payload["burn_title"] = !*burnNoTitle
		payload["burn_story"] = !*burnNoStory
	}
	if *maxSec > 0 {
		payload["max_clip_seconds"] = *maxSec
	}
	if strings.TrimSpace(*rangeRaw) != "" {
		if len(ids) != 1 {
			return fmt.Errorf("--range 仅支持选中 1 个片段（请配合 --ids 或 --top 1 使用）")
		}
		sSec, eSec, err := parseRangeArg(*rangeRaw)
		if err != nil {
			return err
		}
		payload["custom_ranges"] = []map[string]any{
			{"segment_id": ids[0], "start_sec": sSec, "end_sec": eSec},
		}
	}
	var resp map[string]any
	if _, err := client.doJSON("POST", "/api/live/highlights/export/"+recordID, nil, payload, &resp); err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(resp)
	}
	fmt.Printf("导出完成: record=%s 片段数=%d\n", shortID(recordID), len(ids))
	return nil
}

func cmdHighlightsPull(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("highlights pull", flag.ContinueOnError)
	idsRaw := fs.String("ids", "", "指定片段 ID，逗号分隔")
	topN := fs.Int("top", 0, "按评分拉取前 N 段")
	maxSec := fs.Int("max-sec", 0, "导出并拉取时单段最大时长上限（秒，5-600，不改写原始分析窗口）")
	rangeRaw := fs.String("range", "", "精准指定单段起止秒数（如 930:960，仅限选中 1 段）")
	outPath := fs.String("out", ".", "输出目录或目标 .zip 文件路径")
	extract := fs.Bool("extract", false, "拉取后自动解压出 clip.mp4 / danmu.json / storyline.json")
	keepZip := fs.Bool("keep-zip", false, "配合 --extract 使用时保留原始 .zip 文件")
	story := fs.Bool("story", true, "附带剧情素材与 SRT 字幕")
	burn := fs.Bool("burn", false, "额外渲染并打包烧录弹幕与 AI 文案的视频（clip_burned.mp4）")
	burnNoDanmu := fs.Bool("burn-no-danmu", false, "配合 --burn 时关闭弹幕烧录")
	burnNoTitle := fs.Bool("burn-no-title", false, "配合 --burn 时关闭顶部 AI 标题")
	burnNoStory := fs.Bool("burn-no-story", false, "配合 --burn 时关闭开场剧情与关键词标签")
	overwrite := fs.Bool("overwrite", false, "覆盖重导已存在的切片")
	noExport := fs.Bool("no-export", false, "跳过自动导出，仅打包已导出的切片")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() < 1 {
		return fmt.Errorf("用法: evdl highlights pull <record_id> [--ids id1,id2 | --top N] [--max-sec 35] [--range start:end] [--extract] [--out ~/Desktop]")
	}
	client, err := highlightsClient(opts, 10*time.Minute)
	if err != nil {
		return err
	}
	recordID, err := resolveHighlightRecordID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	ids, segs, err := selectSegmentIDs(client, recordID, *idsRaw, *topN)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return fmt.Errorf("没有可拉取的片段")
	}

	// Auto-export missing clips (or always re-export when --max-sec / --range / --overwrite is given)
	if !*noExport {
		hasClip := make(map[string]bool)
		for _, s := range segs {
			if strVal(s["clip_path"]) != "" {
				hasClip[strVal(s["id"])] = true
			}
		}
		needExport := *overwrite || *burn || *maxSec > 0 || strings.TrimSpace(*rangeRaw) != ""
		if !needExport {
			for _, id := range ids {
				if !hasClip[id] {
					needExport = true
					break
				}
			}
		}
		if needExport {
			if !opts.JSON {
				fmt.Fprintf(os.Stderr, "正在导出 %d 个高光片段...\n", len(ids))
			}
			expPayload := map[string]any{
				"segment_ids":          ids,
				"overwrite":            *overwrite || *maxSec > 0 || strings.TrimSpace(*rangeRaw) != "",
				"include_story_assets": *story,
			}
			if *burn {
				expPayload["burn_overlay"] = true
				expPayload["burn_danmu"] = !*burnNoDanmu
				expPayload["burn_title"] = !*burnNoTitle
				expPayload["burn_story"] = !*burnNoStory
			}
			if *maxSec > 0 {
				expPayload["max_clip_seconds"] = *maxSec
			}
			if strings.TrimSpace(*rangeRaw) != "" {
				if len(ids) != 1 {
					return fmt.Errorf("--range 仅支持选中 1 个片段（请配合 --ids 或 --top 1 使用）")
				}
				sSec, eSec, err := parseRangeArg(*rangeRaw)
				if err != nil {
					return err
				}
				expPayload["custom_ranges"] = []map[string]any{
					{"segment_id": ids[0], "start_sec": sSec, "end_sec": eSec},
				}
			}
			if _, err := client.doJSON("POST", "/api/live/highlights/export/"+recordID, nil, expPayload, nil); err != nil {
				return err
			}
		}
	}

	dest := expandHomePath(strings.TrimSpace(*outPath))
	if dest == "" {
		dest = "."
	}
	if !strings.HasSuffix(strings.ToLower(dest), ".zip") {
		dest = filepath.Join(dest, fmt.Sprintf("highlights_%s_%s.zip", shortID(recordID), time.Now().Format("20060102_150405")))
	}
	bundlePayload := map[string]any{
		"segment_ids":          ids,
		"overwrite":            *overwrite || *maxSec > 0 || strings.TrimSpace(*rangeRaw) != "",
		"include_story_assets": *story,
	}
	if *burn {
		bundlePayload["burn_overlay"] = true
		bundlePayload["burn_danmu"] = !*burnNoDanmu
		bundlePayload["burn_title"] = !*burnNoTitle
		bundlePayload["burn_story"] = !*burnNoStory
	}
	if *maxSec > 0 {
		bundlePayload["max_clip_seconds"] = *maxSec
	}
	if strings.TrimSpace(*rangeRaw) != "" {
		if len(ids) != 1 {
			return fmt.Errorf("--range 仅支持选中 1 个片段（请配合 --ids 或 --top 1 使用）")
		}
		sSec, eSec, err := parseRangeArg(*rangeRaw)
		if err != nil {
			return err
		}
		bundlePayload["custom_ranges"] = []map[string]any{
			{"segment_id": ids[0], "start_sec": sSec, "end_sec": eSec},
		}
	}
	written, err := client.downloadFilePost("/api/live/highlights/bundle/"+recordID, bundlePayload, dest, !opts.JSON)
	if err != nil {
		return err
	}
	if *extract {
		extractDir := strings.TrimSuffix(dest, filepath.Ext(dest))
		files, err := unzipHighlightsBundle(dest, extractDir)
		if err != nil {
			return fmt.Errorf("解压高光资源包失败: %w", err)
		}
		if !*keepZip {
			_ = os.Remove(dest)
		}
		mp4Files := make([]string, 0)
		for _, f := range files {
			if strings.HasSuffix(strings.ToLower(f), ".mp4") {
				mp4Files = append(mp4Files, f)
			}
		}
		if opts.JSON {
			out := map[string]any{
				"ok":            true,
				"record_id":     recordID,
				"segment_ids":   ids,
				"extracted_dir": extractDir,
				"files":         files,
				"mp4_files":     mp4Files,
				"size_bytes":    written,
			}
			if *keepZip {
				out["zip_path"] = dest
			}
			return printJSON(out)
		}
		fmt.Printf("高光资源包已解压: %s (%s, %d 个文件)\n", extractDir, formatBytes(written), len(files))
		for _, mp4 := range mp4Files {
			fmt.Printf("  MP4: %s\n", mp4)
		}
		return nil
	}
	if opts.JSON {
		return printJSON(map[string]any{
			"ok":          true,
			"record_id":   recordID,
			"segment_ids": ids,
			"path":        dest,
			"size_bytes":  written,
		})
	}
	fmt.Printf("高光资源包已拉回: %s (%s)\n", dest, formatBytes(written))
	return nil
}

func unzipHighlightsBundle(zipPath, destDir string) ([]string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return nil, err
	}
	destPrefix := absDest + string(os.PathSeparator)
	extracted := make([]string, 0, len(r.File))

	for _, f := range r.File {
		target := filepath.Join(absDest, filepath.FromSlash(f.Name))
		cleanTarget := filepath.Clean(target)
		if cleanTarget != absDest && !strings.HasPrefix(cleanTarget, destPrefix) {
			return nil, fmt.Errorf("检测到不安全的压缩包路径: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return nil, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		out, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = rc.Close()
			return nil, err
		}
		_, copyErr := io.Copy(out, rc)
		closeOutErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return nil, copyErr
		}
		if closeOutErr != nil {
			return nil, closeOutErr
		}
		extracted = append(extracted, cleanTarget)
	}
	return extracted, nil
}

func expandHomePath(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

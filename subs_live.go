package main

import (
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// resolveSubByIDOrName resolves a video subscription by full UUID, >=4 char ID prefix, or exact/unique nickname.
func resolveSubByIDOrName(client *APIClient, query string) (map[string]any, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("订阅 ID 或博主昵称不能为空")
	}
	var subs []map[string]any
	if _, err := client.doJSON(http.MethodGet, "/api/subscribe/list", nil, nil, &subs); err != nil {
		return nil, err
	}
	lower := strings.ToLower(query)
	var prefixMatches []map[string]any
	var nameMatches []map[string]any
	for _, s := range subs {
		id := strVal(s["id"])
		nick := strVal(s["nickname"])
		if strings.EqualFold(id, query) || strings.EqualFold(nick, query) {
			return s, nil
		}
		if strings.HasPrefix(strings.ToLower(id), lower) {
			prefixMatches = append(prefixMatches, s)
		}
		if strings.Contains(strings.ToLower(nick), lower) {
			nameMatches = append(nameMatches, s)
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return nil, fmt.Errorf("短 ID %q 匹配到 %d 个视频订阅，请提供更长前缀", query, len(prefixMatches))
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		return nil, fmt.Errorf("昵称 %q 匹配到 %d 个视频订阅，请使用具体 ID（运行 evdl subs list --search %s 查看）", query, len(nameMatches), query)
	}
	return nil, fmt.Errorf("未找到视频订阅: %s", query)
}

// resolveSubVideoID resolves a subscription video's full UUID within a given subscription by full ID, >=4 char prefix, or platform video_id.
func resolveSubVideoID(client *APIClient, subQuery, vidQuery string) (string, error) {
	vidQuery = strings.TrimSpace(vidQuery)
	if vidQuery == "" {
		return "", errors.New("视频 ID 不能为空")
	}
	target, err := resolveSubByIDOrName(client, subQuery)
	if err != nil {
		return "", err
	}
	fullSubID := strVal(target["id"])
	lowerVid := strings.ToLower(vidQuery)
	var prefixMatches []string
	for page := 1; page <= 10; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {"50"}}
		var resp struct {
			Videos []map[string]any `json:"videos"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullSubID)+"/videos", q, nil, &resp); err != nil {
			return "", err
		}
		for _, v := range resp.Videos {
			id := strVal(v["id"])
			platVID := strVal(v["video_id"])
			if strings.EqualFold(id, vidQuery) || (platVID != "" && strings.EqualFold(platVID, vidQuery)) {
				return id, nil
			}
			if strings.HasPrefix(strings.ToLower(id), lowerVid) {
				prefixMatches = append(prefixMatches, id)
			}
		}
		if len(resp.Videos) < 50 {
			break
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return "", fmt.Errorf("视频短 ID %q 在博主「%s」下匹配到 %d 条作品，请提供更长前缀", vidQuery, strVal(target["nickname"]), len(prefixMatches))
	}
	return "", fmt.Errorf("未在博主「%s」的作品中找到 %q", strVal(target["nickname"]), vidQuery)
}

func resolveLiveSubByIDOrName(client *APIClient, query string) (map[string]any, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("直播订阅 ID 或主播名不能为空")
	}
	var resp struct {
		Success bool             `json:"success"`
		Data    []map[string]any `json:"data"`
	}
	if _, err := client.doJSON(http.MethodGet, "/api/live/subscriptions", nil, nil, &resp); err != nil {
		return nil, err
	}
	lower := strings.ToLower(query)
	var prefixMatches []map[string]any
	var nameMatches []map[string]any
	for _, s := range resp.Data {
		id := strVal(s["id"])
		name := strVal(s["anchor_name"])
		if strings.EqualFold(id, query) || strings.EqualFold(name, query) {
			return s, nil
		}
		if strings.HasPrefix(strings.ToLower(id), lower) {
			prefixMatches = append(prefixMatches, s)
		}
		if strings.Contains(strings.ToLower(name), lower) {
			nameMatches = append(nameMatches, s)
		}
	}
	if len(prefixMatches) == 1 {
		return prefixMatches[0], nil
	}
	if len(prefixMatches) > 1 {
		return nil, fmt.Errorf("短 ID %q 匹配到 %d 个直播订阅，请提供更长前缀", query, len(prefixMatches))
	}
	if len(nameMatches) == 1 {
		return nameMatches[0], nil
	}
	if len(nameMatches) > 1 {
		return nil, fmt.Errorf("主播名 %q 匹配到 %d 个直播订阅，请使用具体 ID（运行 evdl live list 查看）", query, len(nameMatches))
	}
	return nil, fmt.Errorf("未找到直播订阅: %s", query)
}

func resolveLiveRecordByID(client *APIClient, idOrPrefix string) (map[string]any, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	if idOrPrefix == "" {
		return nil, errors.New("录播 ID 不能为空")
	}
	lower := strings.ToLower(idOrPrefix)
	// Scan up to first 200 recent records (2 pages of 100)
	for page := 1; page <= 2; page++ {
		q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {"100"}}
		var resp struct {
			Data  []map[string]any `json:"data"`
			Total int              `json:"total"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/live/records", q, nil, &resp); err != nil {
			return nil, err
		}
		var matches []map[string]any
		for _, r := range resp.Data {
			id := strVal(r["id"])
			if strings.EqualFold(id, idOrPrefix) {
				return r, nil
			}
			if strings.HasPrefix(strings.ToLower(id), lower) {
				matches = append(matches, r)
			}
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return nil, fmt.Errorf("短 ID %q 匹配到 %d 条录播，请提供更长前缀", idOrPrefix, len(matches))
		}
		if len(resp.Data) < 100 {
			break
		}
	}
	return nil, fmt.Errorf("未找到录播记录: %s", idOrPrefix)
}

func cmdSubs(opts GlobalOptions, args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Print(`用法: evdl subs <子命令> [参数] [选项]
（所有目标参数均支持 完整UUID / 8位短ID / 博主昵称）

子命令:
  list                           列出视频订阅（--platform --type --search）
  add <主页链接或文案>            新增博主订阅（--platform --type user|favorite --auto --interval 28800 --quality best --no-nfo）
  config <目标> [选项]           查看或局部修改订阅策略（--nickname --lock-nickname --auto --interval --quality --nfo --skip-upower --status）
  delete <目标> [--delete-files] 移除博主订阅（默认保留已下载本地文件）
  check <目标>                   立即检测该博主新作品
  check-all                      立即检测全部博主新作品
  sync <目标>                    同步博主全部历史作品入库
  batch-download <目标> [选项]   批量下载未下载作品（--count 20 | --all | --days 30，--media-type all|video|image|gallery，--concurrency 1..5，--watch）
  batch-status [目标]            查看单个或全站批量下载进度
  batch-cancel <目标>            立即取消进行中的批量下载
  retry <目标> [--concurrency 1] 重试该博主所有失败作品
  videos <目标>                  查看博主作品列表（--status downloaded|not_downloaded|failed --page --limit）
  download [目标] <视频ID或短ID> 触发下载单条订阅作品（支持 8 位短ID / 完整UUID / 平台视频ID，--sub --quality best）
  pull <目标> <视频ID或短ID>     拉取已下载的订阅作品或图集 ZIP 到本机（--out <目录>）

提示: 运行 evdl subs <子命令> --help 查看全部参数与默认值。
示例:
  evdl subs config 小欲欲 --interval 28800 --auto=true --nfo=true
  evdl subs batch-download 小欲欲 --count 20 --media-type video --concurrency 2 --watch
  evdl subs batch-status --json
`)
		return nil
	}
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		args = args[1:]
	}

	switch sub {
	case "list", "ls":
		fs := flag.NewFlagSet("subs list", flag.ContinueOnError)
		platform := fs.String("platform", "", "按平台过滤")
		subType := fs.String("type", "", "按订阅类型过滤（user | favorite | collection | playlist | channel）")
		search := fs.String("search", "", "按博主昵称关键字过滤")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		q := url.Values{}
		platFilter := strings.ToLower(strings.TrimSpace(*platform))
		typeFilter := strings.ToLower(strings.TrimSpace(*subType))
		if platFilter == "x_favorite" {
			platFilter = "x"
			if typeFilter == "" {
				typeFilter = "favorite"
			}
		} else if platFilter == "x_creator" {
			platFilter = "x"
			if typeFilter == "" {
				typeFilter = "user"
			}
		}
		if platFilter != "" {
			q.Set("platform", platFilter)
		}
		client := newAPIClient(server, token, 30*time.Second)
		var subs []map[string]any
		if _, err := client.doJSON(http.MethodGet, "/api/subscribe/list", q, nil, &subs); err != nil {
			return err
		}
		kw := strings.ToLower(strings.TrimSpace(*search))
		filtered := make([]map[string]any, 0, len(subs))
		for _, s := range subs {
			if typeFilter != "" && strings.ToLower(strings.TrimSpace(strVal(s["subscription_type"]))) != typeFilter {
				continue
			}
			if kw != "" && !strings.Contains(strings.ToLower(strVal(s["nickname"])), kw) {
				continue
			}
			filtered = append(filtered, s)
		}
		if opts.JSON {
			return printJSON(filtered)
		}
		fmt.Printf("视频订阅（共 %d 个）\n", len(filtered))
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tPLAT\tTYPE\tVIDEOS\tAUTO\tNICKNAME")
		for _, s := range filtered {
			fmt.Fprintf(w, "%s\t%s\t%s\t%v\t%v\t%s\n",
				shortID(strVal(s["id"])),
				strings.ToUpper(strVal(s["platform"])),
				defaultDash(strVal(s["subscription_type"])),
				s["video_count"],
				s["auto_download"],
				strVal(s["nickname"]),
			)
		}
		return w.Flush()

	case "add":
		fs := flag.NewFlagSet("subs add", flag.ContinueOnError)
		platformFlag := fs.String("platform", "", "显式指定平台（默认从链接自动识别）")
		subTypeFlag := fs.String("type", "", "订阅类型（user | favorite，X 平台链接含 /likes 自动识别为 favorite，默认 user）")
		autoDownload := fs.Bool("auto", true, "检测到新作品后自动下载（默认开启，--auto=false 关闭）")
		interval := fs.Float64("interval", 28800, "检测周期秒数（默认 28800=8小时，0 表示关闭自动巡检）")
		quality := fs.String("quality", "best", "默认画质（如 best / 1080p）")
		noNFO := fs.Bool("no-nfo", false, "不生成 Emby/Jellyfin NFO 刮削文件")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs add <博主主页链接或分享文案> [--platform ...] [--type user|favorite] [--auto] [--interval 28800]")
		}
		rawInput := strings.Join(fs.Args(), " ")
		cleanURL, detectedPlat, _, err := sniffURLAndRoute(rawInput)
		if err != nil {
			return err
		}
		plat := strings.ToLower(strings.TrimSpace(*platformFlag))
		subType := strings.ToLower(strings.TrimSpace(*subTypeFlag))
		if plat == "x_favorite" {
			plat = "x"
			if subType == "" {
				subType = "favorite"
			}
		}
		if plat == "" {
			if detectedPlat == "universal" {
				return errors.New("无法从链接自动识别视频订阅平台，请通过 --platform 指定（如 douyin / youtube / bilibili / xiaohongshu / kuaishou / tiktok / x）")
			}
			plat = detectedPlat
		}
		if subType != "" {
			switch subType {
			case "user", "favorite", "collection", "playlist", "channel":
			default:
				return fmt.Errorf("无效的 --type: %q（支持 user | favorite | collection | playlist | channel）", *subTypeFlag)
			}
		} else if plat == "x" {
			if strings.Contains(strings.ToLower(cleanURL), "/likes") {
				subType = "favorite"
			} else {
				subType = "user"
			}
		}

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 90*time.Second)
		payload := map[string]any{
			"platform":        plat,
			"profile_url":     cleanURL,
			"update_interval": *interval,
			"auto_download":   strconv.FormatBool(*autoDownload),
			"generate_nfo":    strconv.FormatBool(!*noNFO),
			"quality":         *quality,
		}
		if subType != "" {
			payload["subscription_type"] = subType
		}
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/add", nil, payload, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		if subType != "" {
			fmt.Printf("已添加视频订阅 [%s/%s]\n", strings.ToUpper(plat), subType)
		} else {
			fmt.Printf("已添加视频订阅 [%s]\n", strings.ToUpper(plat))
		}
		if id := firstNonEmpty(resp, "id", "subscription_id"); id != "" {
			fmt.Printf("  ID   : %s\n", id)
		}
		if nick := firstNonEmpty(resp, "nickname"); nick != "" {
			fmt.Printf("  博主 : %s\n", nick)
		}
		return nil

	case "delete", "rm":
		fs := flag.NewFlagSet("subs delete", flag.ContinueOnError)
		deleteFiles := fs.Bool("delete-files", false, "同时删除该博主已下载的本地媒体文件（默认保留）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs delete <订阅ID/短ID/昵称> [--delete-files]")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		q := url.Values{"delete_files": {strconv.FormatBool(*deleteFiles)}}
		var resp map[string]any
		if _, err := client.doJSON(http.MethodDelete, "/api/subscribe/"+url.PathEscape(fullID), q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已移除视频订阅: %s (%s)\n", strVal(target["nickname"]), shortID(fullID))
		return nil

	case "check":
		fs := flag.NewFlagSet("subs check", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs check <订阅ID/短ID/昵称>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 120*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/"+url.PathEscape(fullID)+"/check", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已触发订阅更新检测: %s (%s)\n", strVal(target["nickname"]), shortID(fullID))
		return nil

	case "check-all":
		fs := flag.NewFlagSet("subs check-all", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 60*time.Second)
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/check_all", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Println("已触发全部订阅更新检测")
		return nil

	case "sync":
		fs := flag.NewFlagSet("subs sync", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs sync <订阅ID/短ID/昵称>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 120*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/"+url.PathEscape(fullID)+"/sync_videos", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已触发历史作品同步入库: %s (%s)\n", strVal(target["nickname"]), shortID(fullID))
		return nil

	case "retry":
		fs := flag.NewFlagSet("subs retry", flag.ContinueOnError)
		quality := fs.String("quality", "best", "重试画质")
		concurrency := fs.Int("concurrency", 1, "并发数 1~5（防风控建议 1~2）")
		batchSize := fs.Int("batch-size", 0, "并发数别名（同 --concurrency）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs retry <订阅ID/短ID/昵称> [--concurrency 1] [--quality best]")
		}
		conc := *concurrency
		if *batchSize > 0 {
			conc = *batchSize
		}
		if conc < 1 || conc > 5 {
			return errors.New("并发数必须在 1~5 之间（防风控建议 1~2）")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 60*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/"+url.PathEscape(fullID)+"/batch_download/retry", nil, map[string]any{
			"quality":    *quality,
			"batch_size": conc,
		}, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已触发失败视频重试: %s (%s)\n", strVal(target["nickname"]), shortID(fullID))
		if msg := strVal(resp["message"]); msg != "" {
			fmt.Printf("  详情 : %s\n", msg)
		}
		return nil

	case "batch-download", "batch", "batch-dl":
		fs := flag.NewFlagSet("subs batch-download", flag.ContinueOnError)
		count := fs.Int("count", 20, "按最新作品数量下载（如 10 / 20 / 50，-1 表示全部未下载）")
		all := fs.Bool("all", false, "下载全部未下载作品（等价 --count -1）")
		days := fs.Int("days", 0, "按发布时间下载最近 N 天未下载作品（如 7 / 30 / 90，与 --count/--all 互斥）")
		mediaType := fs.String("media-type", "all", "内容筛选: all | video | image | gallery")
		concurrency := fs.Int("concurrency", 1, "并发数 1~5（防风控建议 1~2）")
		batchSize := fs.Int("batch-size", 0, "并发数别名（同 --concurrency）")
		quality := fs.String("quality", "best", "下载画质（默认 best）")
		watch := fs.Bool("watch", false, "等待并持续输出批量下载进度直到结束")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs batch-download <订阅ID/短ID/昵称> [--count 20 | --all | --days 30] [--media-type all|video|image] [--concurrency 1] [--quality best] [--watch]")
		}

		setFlags := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

		if setFlags["days"] && (setFlags["count"] || *all) {
			return errors.New("--days（按时间下载）与 --count / --all（按数量下载）互斥，请只选择一种下载范围")
		}
		if setFlags["days"] && *days <= 0 {
			return errors.New("--days 必须为正整数（如 7 / 30 / 90）")
		}
		if setFlags["count"] && *count == 0 {
			return errors.New("--count 不能为 0（请指定正整数，或传 -1 / --all 表示全部）")
		}

		conc := *concurrency
		if setFlags["batch-size"] {
			conc = *batchSize
		}
		if conc < 1 || conc > 5 {
			return errors.New("并发数必须在 1~5 之间（防风控建议 1~2）")
		}

		mtRaw := strings.ToLower(strings.TrimSpace(*mediaType))
		mtAPI := ""
		switch mtRaw {
		case "", "all":
			mtAPI = ""
		case "video", "videos":
			mtAPI = "video"
		case "image", "images", "gallery", "note", "photo", "photos":
			mtAPI = "image"
		default:
			return fmt.Errorf("无效的 --media-type: %q（支持 all | video | image | gallery）", *mediaType)
		}

		payload := map[string]any{
			"quality":    *quality,
			"batch_size": conc,
		}
		scopeLabel := ""
		if setFlags["days"] {
			payload["type"] = "time"
			payload["days"] = *days
			scopeLabel = fmt.Sprintf("最近 %d 天", *days)
		} else {
			payload["type"] = "count"
			c := *count
			if *all || c < 0 {
				c = -1
				scopeLabel = "全部未下载"
			} else {
				scopeLabel = fmt.Sprintf("最近 %d 个", c)
			}
			payload["count"] = c
		}
		if mtAPI != "" {
			payload["media_type"] = mtAPI
		}

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 60*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		nick := strVal(target["nickname"])

		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/"+url.PathEscape(fullID)+"/batch_download", nil, payload, &resp); err != nil {
			return err
		}

		queuedCount := intVal(resp["count"])
		if !*watch || queuedCount == 0 {
			if opts.JSON {
				resp["subscription_id"] = fullID
				resp["nickname"] = nick
				resp["request"] = payload
				return printJSON(resp)
			}
			mtLabel := "全部"
			if mtAPI == "video" {
				mtLabel = "仅视频"
			} else if mtAPI == "image" {
				mtLabel = "仅图集"
			}
			fmt.Printf("批量下载结果: %s (%s)\n", nick, shortID(fullID))
			fmt.Printf("  策略 : %s · %s · %d 并发 · 画质 %s\n", scopeLabel, mtLabel, conc, *quality)
			fmt.Printf("  数量 : %d\n", queuedCount)
			if msg := strVal(resp["message"]); msg != "" {
				fmt.Printf("  状态 : %s\n", msg)
			}
			return nil
		}

		// --watch: 轮询 GET /api/subscribe/{id} 直到 batch_download_status 结束
		if !opts.JSON {
			fmt.Printf("已启动批量下载: %s (%s)，共 %d 条（%s · %d 并发），正在跟踪进度...\n", nick, shortID(fullID), queuedCount, scopeLabel, conc)
		}
		var latest map[string]any
		lastLine := ""
		for {
			time.Sleep(2 * time.Second)
			var cur map[string]any
			if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullID), nil, nil, &cur); err != nil {
				return err
			}
			latest = cur
			st := strVal(cur["batch_download_status"])
			comp := intVal(cur["batch_download_completed"])
			tot := intVal(cur["batch_download_total"])
			fail := intVal(cur["batch_download_failed"])
			prog := intVal(cur["batch_download_progress"])
			line := fmt.Sprintf("  [%s] 进度 %d%% (%d/%d, 失败 %d)", defaultDash(st), prog, comp, tot, fail)
			if !opts.JSON && line != lastLine {
				fmt.Println(line)
				lastLine = line
			}
			if st != "downloading" {
				break
			}
		}
		if opts.JSON {
			return printJSON(map[string]any{
				"subscription_id": fullID,
				"nickname":        nick,
				"request":         payload,
				"submitted":       resp,
				"final":           latest,
			})
		}
		fmt.Printf("批量下载结束: %s -> %s\n", nick, defaultDash(strVal(latest["batch_download_status"])))
		return nil

	case "batch-status", "batch-progress":
		fs := flag.NewFlagSet("subs batch-status", flag.ContinueOnError)
		showAll := fs.Bool("all", false, "无参数时显示所有订阅（默认仅显示正在下载或有批量下载记录的订阅）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)

		if fs.NArg() > 0 {
			target, err := resolveSubByIDOrName(client, fs.Arg(0))
			if err != nil {
				return err
			}
			fullID := strVal(target["id"])
			var detail map[string]any
			if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullID), nil, nil, &detail); err != nil {
				return err
			}
			if opts.JSON {
				return printJSON(map[string]any{
					"id":                        fullID,
					"nickname":                  detail["nickname"],
					"platform":                  detail["platform"],
					"sync_status":               detail["sync_status"],
					"sync_progress":             detail["sync_progress"],
					"batch_download_status":     detail["batch_download_status"],
					"batch_download_progress":   detail["batch_download_progress"],
					"batch_download_completed":  detail["batch_download_completed"],
					"batch_download_total":      detail["batch_download_total"],
					"batch_download_failed":     detail["batch_download_failed"],
					"batch_download_start_time": detail["batch_download_start_time"],
				})
			}
			fmt.Printf("批量下载状态: %s (%s)\n", strVal(detail["nickname"]), shortID(fullID))
			fmt.Printf("  同步状态 : %s\n", defaultDash(strVal(detail["sync_status"])))
			fmt.Printf("  批量状态 : %s\n", defaultDash(strVal(detail["batch_download_status"])))
			fmt.Printf("  进度     : %d%% (%d/%d, 失败 %d)\n",
				intVal(detail["batch_download_progress"]),
				intVal(detail["batch_download_completed"]),
				intVal(detail["batch_download_total"]),
				intVal(detail["batch_download_failed"]),
			)
			if st := strVal(detail["batch_download_start_time"]); st != "" {
				fmt.Printf("  开始时间 : %s\n", st)
			}
			return nil
		}

		var subs []map[string]any
		if _, err := client.doJSON(http.MethodGet, "/api/subscribe/list", nil, nil, &subs); err != nil {
			return err
		}
		var rows []map[string]any
		for _, s := range subs {
			bst := strVal(s["batch_download_status"])
			sst := strVal(s["sync_status"])
			if *showAll || bst != "" || sst == "syncing" {
				rows = append(rows, s)
			}
		}
		if opts.JSON {
			return printJSON(rows)
		}
		fmt.Printf("订阅批量下载状态（匹配 %d / 总计 %d 个）\n", len(rows), len(subs))
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tPLAT\tSYNC\tBATCH\tPROGRESS\tFAILED\tNICKNAME")
		for _, s := range rows {
			prog := "-"
			if tot := intVal(s["batch_download_total"]); tot > 0 {
				prog = fmt.Sprintf("%d/%d (%d%%)", intVal(s["batch_download_completed"]), tot, intVal(s["batch_download_progress"]))
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
				shortID(strVal(s["id"])),
				strings.ToUpper(strVal(s["platform"])),
				defaultDash(strVal(s["sync_status"])),
				defaultDash(strVal(s["batch_download_status"])),
				prog,
				intVal(s["batch_download_failed"]),
				strVal(s["nickname"]),
			)
		}
		return w.Flush()

	case "batch-cancel", "cancel-batch":
		fs := flag.NewFlagSet("subs batch-cancel", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs batch-cancel <订阅ID/短ID/昵称>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/"+url.PathEscape(fullID)+"/batch_download/cancel", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("取消批量下载: %s (%s)\n", strVal(target["nickname"]), shortID(fullID))
		if msg := strVal(resp["message"]); msg != "" {
			fmt.Printf("  结果 : %s\n", msg)
		}
		return nil

	case "videos":
		fs := flag.NewFlagSet("subs videos", flag.ContinueOnError)
		status := fs.String("status", "", "状态筛选: downloaded | not_downloaded | failed | downloading")
		page := fs.Int("page", 1, "页码（从 1 开始）")
		limit := fs.Int("limit", 20, "每页条数")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs videos <订阅ID/短ID/昵称> [--status downloaded|not_downloaded] [--page 1] [--limit 20]")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		q := url.Values{
			"page":      {strconv.Itoa(maxInt(*page, 1))},
			"page_size": {strconv.Itoa(maxInt(*limit, 1))},
		}
		if *status != "" && *status != "all" {
			q.Set("status", *status)
		}
		var resp struct {
			Videos             []map[string]any `json:"videos"`
			Total              int              `json:"total"`
			DownloadedCount    int              `json:"downloaded_count"`
			NotDownloadedCount int              `json:"not_downloaded_count"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullID)+"/videos", q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{
				"subscription": target,
				"total":        resp.Total,
				"downloaded":   resp.DownloadedCount,
				"pending":      resp.NotDownloadedCount,
				"videos":       resp.Videos,
			})
		}
		fmt.Printf("博主「%s」作品列表（第 %d 页，共 %d 条；已下 %d / 未下 %d）\n",
			strVal(target["nickname"]), *page, resp.Total, resp.DownloadedCount, resp.NotDownloadedCount)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "VID_ID\tSTATUS\tRES\tDUR\tTASK_ID\tTITLE")
		for _, v := range resp.Videos {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
				shortID(strVal(v["id"])),
				strVal(v["status"]),
				defaultDash(strVal(v["resolution"])),
				defaultDash(formatDurationAny(v["duration"])),
				defaultDash(shortID(strVal(v["download_task_id"]))),
				truncateRunes(strVal(v["title"]), 42),
			)
		}
		return w.Flush()

	case "download", "dl":
		fs := flag.NewFlagSet("subs download", flag.ContinueOnError)
		subFlag := fs.String("sub", "", "可选：指定订阅ID/短ID/昵称以解析视频短ID（兼容旧版服务端）")
		quality := fs.String("quality", "best", "画质设置")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs download [订阅ID/短ID/昵称] <视频ID/短ID> [--sub <订阅>] [--quality best]")
		}
		subQuery := strings.TrimSpace(*subFlag)
		videoID := strings.TrimSpace(fs.Arg(0))
		if fs.NArg() >= 2 {
			subQuery = strings.TrimSpace(fs.Arg(0))
			videoID = strings.TrimSpace(fs.Arg(1))
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 60*time.Second)
		if subQuery != "" {
			resolvedID, err := resolveSubVideoID(client, subQuery, videoID)
			if err != nil {
				return err
			}
			videoID = resolvedID
		}
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/subscribe/video/"+url.PathEscape(videoID)+"/download", nil, map[string]any{
			"quality": *quality,
		}, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		msg := firstNonEmpty(resp, "message")
		if msg == "" {
			msg = "已提交订阅视频下载"
		}
		fmt.Printf("%s: %s\n", msg, shortID(firstNonEmpty(resp, "video_id", videoID)))
		if tid := strVal(resp["task_id"]); tid != "" {
			fmt.Printf("  任务ID: %s\n", tid)
		}
		return nil

	case "pull":
		fs := flag.NewFlagSet("subs pull", flag.ContinueOnError)
		outPath := fs.String("out", ".", "输出目录或文件路径")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() < 2 {
			return errors.New("用法: evdl subs pull <订阅ID/短ID/昵称> <视频ID/短ID> [--out <目录>]")
		}
		subQuery, vidQuery := fs.Arg(0), fs.Arg(1)
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveSubByIDOrName(client, subQuery)
		if err != nil {
			return err
		}
		fullSubID := strVal(target["id"])

		// Search downloaded videos of this subscription for matching video ID or short prefix
		var matched map[string]any
		lowerVid := strings.ToLower(vidQuery)
		for page := 1; page <= 5 && matched == nil; page++ {
			q := url.Values{"page": {strconv.Itoa(page)}, "page_size": {"50"}, "status": {"downloaded"}}
			var resp struct {
				Videos []map[string]any `json:"videos"`
			}
			if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullSubID)+"/videos", q, nil, &resp); err != nil {
				return err
			}
			for _, v := range resp.Videos {
				id := strVal(v["id"])
				tid := strVal(v["download_task_id"])
				if strings.HasPrefix(strings.ToLower(id), lowerVid) || strings.HasPrefix(strings.ToLower(tid), lowerVid) {
					matched = v
					break
				}
			}
			if len(resp.Videos) < 50 {
				break
			}
		}
		if matched == nil {
			return fmt.Errorf("未在博主「%s」已下载作品中找到 %q（若尚未下载，请先运行 evdl subs download）", strVal(target["nickname"]), vidQuery)
		}

		// Reuse unified pullResolvedTask (supports both MP4 and gallery ZIP!)
		pseudoTask := map[string]any{
			"id":                firstNonEmpty(matched, "download_task_id", "id"),
			"filename":          strVal(matched["filename"]),
			"task_type_display": strVal(matched["media_type"]),
		}
		res, err := pullResolvedTask(client, pseudoTask, *outPath, !opts.JSON)
		if err != nil {
			return err
		}
		if opts.JSON {
			res["subscription"] = strVal(target["nickname"])
			res["video_id"] = strVal(matched["id"])
			return printJSON(res)
		}
		return nil

	case "config", "cfg", "set":
		fs := flag.NewFlagSet("subs config", flag.ContinueOnError)
		nickname := fs.String("nickname", "", "自定义博主昵称")
		lockNick := fs.Bool("lock-nickname", false, "锁定昵称防止同步时覆盖 (true/false)")
		autoDownload := fs.Bool("auto", false, "发现新作品自动下载 (true/false)")
		interval := fs.Float64("interval", 0, "自动检测周期秒数（如 28800=8小时，0=关闭自动检测）")
		quality := fs.String("quality", "", "默认画质（如 best / 1080p）")
		genNFO := fs.Bool("nfo", false, "生成 Emby/Jellyfin NFO 刮削文件 (true/false)")
		skipUpower := fs.Bool("skip-upower", false, "跳过 B 站充电专属视频 (true/false)")
		status := fs.String("status", "", "订阅状态: active | paused")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl subs config <订阅ID/短ID/昵称> [--auto=true] [--interval 28800] [--quality best] [--nfo=true] [--status active|paused]")
		}

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])

		// 仅收集用户显式传入的字段，避免覆盖其他未修改配置
		setFlags := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

		payload := map[string]any{}
		if setFlags["nickname"] {
			payload["nickname"] = *nickname
		}
		if setFlags["lock-nickname"] {
			payload["nickname_locked"] = strconv.FormatBool(*lockNick)
		}
		if setFlags["auto"] {
			payload["auto_download"] = strconv.FormatBool(*autoDownload)
		}
		if setFlags["interval"] {
			payload["update_interval"] = *interval
		}
		if setFlags["quality"] {
			payload["quality"] = *quality
		}
		if setFlags["nfo"] {
			payload["generate_nfo"] = strconv.FormatBool(*genNFO)
		}
		if setFlags["skip-upower"] {
			payload["skip_bilibili_upower"] = strconv.FormatBool(*skipUpower)
		}
		if setFlags["status"] {
			payload["status"] = *status
		}

		var cfgResp map[string]any
		if len(payload) > 0 {
			if _, err := client.doJSON(http.MethodPut, "/api/subscribe/"+url.PathEscape(fullID), nil, payload, &cfgResp); err != nil {
				return err
			}
		} else {
			if _, err := client.doJSON(http.MethodGet, "/api/subscribe/"+url.PathEscape(fullID), nil, nil, &cfgResp); err != nil {
				return err
			}
		}
		if opts.JSON {
			return printJSON(cfgResp)
		}
		if len(payload) > 0 {
			fmt.Printf("已更新视频订阅配置: %s (%s)\n", strVal(cfgResp["nickname"]), shortID(fullID))
		} else {
			fmt.Printf("视频订阅配置: %s (%s)\n", strVal(cfgResp["nickname"]), shortID(fullID))
		}
		fmt.Printf("  平台         : %s\n", strings.ToUpper(strVal(cfgResp["platform"])))
		if st := strVal(cfgResp["subscription_type"]); st != "" {
			fmt.Printf("  订阅类型     : %s\n", st)
		}
		fmt.Printf("  状态         : %v\n", cfgResp["status"])
		fmt.Printf("  自动下载     : %v\n", cfgResp["auto_download"])
		fmt.Printf("  检测周期(秒) : %v\n", cfgResp["update_interval"])
		fmt.Printf("  默认画质     : %v\n", cfgResp["quality"])
		fmt.Printf("  生成 NFO     : %v\n", cfgResp["generate_nfo"])
		fmt.Printf("  昵称锁定     : %v\n", cfgResp["nickname_locked"])
		fmt.Printf("  跳过充电视频 : %v\n", cfgResp["skip_bilibili_upower"])
		fmt.Printf("  同步状态     : %s\n", defaultDash(strVal(cfgResp["sync_status"])))
		if bst := strVal(cfgResp["batch_download_status"]); bst != "" {
			fmt.Printf("  批量下载     : %s (%d/%d, 失败 %d)\n",
				bst,
				intVal(cfgResp["batch_download_completed"]),
				intVal(cfgResp["batch_download_total"]),
				intVal(cfgResp["batch_download_failed"]),
			)
		}
		return nil

	default:
		return fmt.Errorf("未知 subs 子命令: %s（支持 list / add / delete / config / check / check-all / sync / batch-download / batch-status / batch-cancel / retry / videos / download / pull）", sub)
	}
}

func cmdLive(opts GlobalOptions, args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Print(`用法: evdl live <子命令> [参数] [选项]
（所有直播间参数均支持 完整UUID / 8位短ID / 主播名称）

子命令:
  status                         查看直播间实时开播与录制状态（--online --platform --search）
  list                           查看直播订阅列表（--platform --search）
  add <直播间链接或文案> [选项]   新增直播监控（支持全量 17 项录制参数）
  config <目标> [选项]           查看或局部修改全部 17 项录制细节（--quality --monitor --check-interval --auto-record --notify --split --split-duration --subtitle --danmu --danmu-export --compat-mode --date-folder --mp4 --retention-days --output-format --max-duration --record-windows）
  delete <目标>                  删除直播间监控订阅
  refresh <目标>                 立即刷新单个直播间开播状态
  start <目标>                   手动立即开始录制
  stop <目标>                    手动立即停止录制
  records [选项]                 查看历史录播列表（含 DANMU 标记，--sub --status --page --limit）
  records delete <录播短ID>      删除单条历史录播（默认保留物理文件，加 --delete-file 连删文件）
  pull <录播短ID> [选项]         拉取录播原片或伴随文件（--list-files / --danmu / --srt / --ass / --xml / --companions / --out）

提示: 运行 evdl live <子命令> --help 查看全部参数与默认值。
示例:
  evdl live config 笑笑k --danmu=true --retention-days 7 --date-folder=true
  evdl live pull 41e42c84 --list-files
  evdl live pull 41e42c84 --danmu --srt --out ./downloads
`)
		return nil
	}
	sub := "status"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		args = args[1:]
	}

	switch sub {
	case "status", "list", "ls":
		fs := flag.NewFlagSet("live "+sub, flag.ContinueOnError)
		onlineOnly := fs.Bool("online", false, "仅显示正在开播或录制中的直播间")
		platform := fs.String("platform", "", "按平台过滤")
		search := fs.String("search", "", "按主播名称关键字过滤")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 20*time.Second)

		endpoint := "/api/live/status"
		q := url.Values{}
		if sub == "list" || sub == "ls" {
			endpoint = "/api/live/subscriptions"
			if *platform != "" {
				q.Set("platform", *platform)
			}
		}
		var resp struct {
			Success bool             `json:"success"`
			Data    []map[string]any `json:"data"`
		}
		if _, err := client.doJSON(http.MethodGet, endpoint, q, nil, &resp); err != nil {
			return err
		}

		kw := strings.ToLower(strings.TrimSpace(*search))
		items := make([]map[string]any, 0, len(resp.Data))
		for _, it := range resp.Data {
			if *platform != "" && !strings.EqualFold(strVal(it["platform"]), *platform) {
				continue
			}
			if kw != "" && !strings.Contains(strings.ToLower(strVal(it["anchor_name"])), kw) {
				continue
			}
			live, _ := it["is_live"].(bool)
			rec, _ := it["is_recording"].(bool)
			if *onlineOnly && !live && !rec {
				continue
			}
			items = append(items, it)
		}
		if opts.JSON {
			return printJSON(items)
		}
		fmt.Printf("直播监控（共 %d 个）\n", len(items))
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tPLAT\tLIVE\tRECORDING\tANCHOR")
		for _, it := range items {
			live, _ := it["is_live"].(bool)
			rec, _ := it["is_recording"].(bool)
			liveStr := "OFF"
			if live {
				liveStr = "LIVE"
			}
			recStr := "-"
			if rec {
				recStr = "REC"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
				shortID(strVal(it["id"])),
				strings.ToUpper(strVal(it["platform"])),
				liveStr,
				recStr,
				strVal(it["anchor_name"]),
			)
		}
		return w.Flush()

	case "add":
		fs := flag.NewFlagSet("live add", flag.ContinueOnError)
		platform := fs.String("platform", "", "显式指定平台（留空自动识别）")
		quality := fs.String("quality", "原画", "录制画质（如 原画 / 超清 / best）")
		autoRecord := fs.Bool("auto-record", true, "开播自动录制（默认开启）")
		monitor := fs.Bool("monitor", true, "开启状态监控（默认开启）")
		checkInterval := fs.Int("check-interval", 60, "开播检测间隔秒数（默认 60）")
		notify := fs.Bool("notify", true, "开播/录制通知（默认开启）")
		danmu := fs.Bool("danmu", false, "开启弹幕录制")
		danmuExport := fs.Bool("danmu-export", true, "下播自动导出弹幕文件（默认开启）")
		autoMP4 := fs.Bool("mp4", true, "下播自动转封装 MP4（默认开启）")
		subtitle := fs.Bool("subtitle", false, "自动生成字幕")
		split := fs.Bool("split", false, "开启按时长自动分段")
		splitDuration := fs.Int("split-duration", 3600, "分段时长秒数（默认 3600=1小时）")
		compatMode := fs.Bool("compat-mode", false, "开启兼容模式录制")
		dateFolder := fs.Bool("date-folder", false, "按日期分目录存储")
		retentionDays := fs.Int("retention-days", 0, "录播保留天数（0 表示永久保留）")
		recordWindows := fs.String("record-windows", "", "定时录制时段 JSON（可选）")
		name := fs.String("name", "", "自定义主播名称（可选）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live add <直播间链接> [--auto-record] [--danmu] [--retention-days 7] [--mp4] [--date-folder]")
		}
		cleanURL, _, _, err := sniffURLAndRoute(strings.Join(fs.Args(), " "))
		if err != nil {
			return err
		}
		q := url.Values{
			"room_url":             {cleanURL},
			"quality":              {*quality},
			"auto_record":          {strconv.FormatBool(*autoRecord)},
			"monitor_enabled":      {strconv.FormatBool(*monitor)},
			"check_interval":       {strconv.Itoa(*checkInterval)},
			"notification_enabled": {strconv.FormatBool(*notify)},
			"danmu_enabled":        {strconv.FormatBool(*danmu)},
			"danmu_export":         {strconv.FormatBool(*danmuExport)},
			"auto_convert_mp4":     {strconv.FormatBool(*autoMP4)},
			"generate_subtitle":    {strconv.FormatBool(*subtitle)},
			"split_enabled":        {strconv.FormatBool(*split)},
			"split_duration":       {strconv.Itoa(*splitDuration)},
			"compat_mode":          {strconv.FormatBool(*compatMode)},
			"enable_date_folder":   {strconv.FormatBool(*dateFolder)},
			"retention_days":       {strconv.Itoa(*retentionDays)},
		}
		if *platform != "" {
			q.Set("platform", *platform)
		}
		if *name != "" {
			q.Set("stream_name", *name)
		}
		if strings.TrimSpace(*recordWindows) != "" {
			q.Set("record_windows", strings.TrimSpace(*recordWindows))
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 60*time.Second)
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/live/subscriptions", q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已添加直播监控: %s\n", cleanURL)
		return nil

	case "config", "cfg", "set":
		fs := flag.NewFlagSet("live config", flag.ContinueOnError)
		quality := fs.String("quality", "", "录制画质（如 原画 / 超清 / best）")
		autoRecord := fs.Bool("auto-record", false, "开播自动录制 (true/false)")
		monitor := fs.Bool("monitor", false, "状态监控开关 (true/false)")
		checkInterval := fs.Int("check-interval", 60, "开播检测间隔秒数")
		outputFormat := fs.String("output-format", "", "录制封装格式（如 ts / flv / mkv）")
		split := fs.Bool("split", false, "自动分段开关 (true/false)")
		splitDuration := fs.Int("split-duration", 3600, "分段时长秒数")
		maxDuration := fs.Int("max-duration", 0, "单次最大录制时长秒数（0 表示不限）")
		subtitle := fs.Bool("subtitle", false, "自动生成字幕 (true/false)")
		autoMP4 := fs.Bool("mp4", false, "下播自动转封装 MP4 (true/false)")
		danmu := fs.Bool("danmu", false, "弹幕录制开关 (true/false)")
		danmuExport := fs.Bool("danmu-export", false, "自动导出弹幕文件 (true/false)")
		compatMode := fs.Bool("compat-mode", false, "兼容模式录制 (true/false)")
		dateFolder := fs.Bool("date-folder", false, "按日期分目录存储 (true/false)")
		notify := fs.Bool("notify", false, "开播/录制通知开关 (true/false)")
		retentionDays := fs.Int("retention-days", 0, "历史录播保留天数（0 表示永久保留）")
		recordWindows := fs.String("record-windows", "", "定时录制时段 JSON（如 '[]' 清空）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live config <直播ID/短ID/主播名> [--danmu=true] [--retention-days 7] [--auto-record=true] [--mp4=true] [--split=true --split-duration 3600]")
		}

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveLiveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])

		// 仅收集用户显式传入的字段，绝不误覆盖其他已有配置
		setFlags := map[string]bool{}
		fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

		q := url.Values{}
		if setFlags["quality"] {
			q.Set("quality", *quality)
		}
		if setFlags["auto-record"] {
			q.Set("auto_record", strconv.FormatBool(*autoRecord))
		}
		if setFlags["monitor"] {
			q.Set("monitor_enabled", strconv.FormatBool(*monitor))
		}
		if setFlags["check-interval"] {
			q.Set("check_interval", strconv.Itoa(*checkInterval))
		}
		if setFlags["output-format"] {
			q.Set("output_format", *outputFormat)
		}
		if setFlags["split"] {
			q.Set("split_enabled", strconv.FormatBool(*split))
		}
		if setFlags["split-duration"] {
			q.Set("split_duration", strconv.Itoa(*splitDuration))
		}
		if setFlags["max-duration"] {
			q.Set("max_duration", strconv.Itoa(*maxDuration))
		}
		if setFlags["subtitle"] {
			q.Set("generate_subtitle", strconv.FormatBool(*subtitle))
		}
		if setFlags["mp4"] {
			q.Set("auto_convert_mp4", strconv.FormatBool(*autoMP4))
		}
		if setFlags["danmu"] {
			q.Set("danmu_enabled", strconv.FormatBool(*danmu))
		}
		if setFlags["danmu-export"] {
			q.Set("danmu_export", strconv.FormatBool(*danmuExport))
		}
		if setFlags["compat-mode"] {
			q.Set("compat_mode", strconv.FormatBool(*compatMode))
		}
		if setFlags["date-folder"] {
			q.Set("enable_date_folder", strconv.FormatBool(*dateFolder))
		}
		if setFlags["notify"] {
			q.Set("notification_enabled", strconv.FormatBool(*notify))
		}
		if setFlags["retention-days"] {
			q.Set("retention_days", strconv.Itoa(*retentionDays))
		}
		if setFlags["record-windows"] {
			q.Set("record_windows", strings.TrimSpace(*recordWindows))
		}

		updated := len(q) > 0
		if updated {
			if _, err := client.doJSON(http.MethodPut, "/api/live/subscriptions/"+url.PathEscape(fullID)+"/config", q, nil, nil); err != nil {
				return err
			}
		}

		var getResp struct {
			Success bool           `json:"success"`
			Data    map[string]any `json:"data"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/live/subscriptions/"+url.PathEscape(fullID)+"/config", nil, nil, &getResp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{
				"ok":          true,
				"updated":     updated,
				"id":          fullID,
				"anchor_name": strVal(target["anchor_name"]),
				"config":      getResp.Data,
			})
		}
		c := getResp.Data
		if updated {
			fmt.Printf("已更新直播录制配置: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		} else {
			fmt.Printf("直播录制配置: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		}
		fmt.Printf("  画质 / 格式    : %v / %v\n", c["quality"], c["output_format"])
		fmt.Printf("  监控 / 自动录  : monitor=%v  auto_record=%v  interval=%vs\n", c["monitor_enabled"], c["auto_record"], c["check_interval"])
		fmt.Printf("  弹幕 / 导出    : danmu=%v  danmu_export=%v\n", c["danmu_enabled"], c["danmu_export"])
		fmt.Printf("  转 MP4 / 字幕  : auto_mp4=%v  subtitle=%v  compat=%v\n", c["auto_convert_mp4"], c["generate_subtitle"], c["compat_mode"])
		fmt.Printf("  分段 / 保留天  : split=%v (%vs)  date_folder=%v  retention_days=%v\n", c["split_enabled"], c["split_duration"], c["enable_date_folder"], c["retention_days"])
		fmt.Printf("  通知 / 录制窗  : notify=%v  windows=%v\n", c["notification_enabled"], c["record_windows"])
		return nil

	case "delete", "rm":
		fs := flag.NewFlagSet("live delete", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live delete <直播ID/短ID/主播名>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveLiveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodDelete, "/api/live/subscriptions/"+url.PathEscape(fullID), nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已删除直播监控: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		return nil

	case "refresh":
		fs := flag.NewFlagSet("live refresh", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live refresh <直播ID/短ID/主播名>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 45*time.Second)
		target, err := resolveLiveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/live/status/refresh/"+url.PathEscape(fullID), nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已刷新直播状态: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		return nil

	case "start":
		fs := flag.NewFlagSet("live start", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live start <直播ID/短ID/主播名>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 45*time.Second)
		target, err := resolveLiveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/live/record/start/"+url.PathEscape(fullID), nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已启动录制: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		return nil

	case "stop":
		fs := flag.NewFlagSet("live stop", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live stop <直播ID/短ID/主播名>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		target, err := resolveLiveSubByIDOrName(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(target["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/live/record/stop/"+url.PathEscape(fullID), nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已停止录制: %s (%s)\n", strVal(target["anchor_name"]), shortID(fullID))
		return nil

	case "records", "rec":
		if len(args) > 0 && (args[0] == "delete" || args[0] == "rm") {
			return cmdLiveRecordDelete(opts, args[1:])
		}
		fs := flag.NewFlagSet("live records", flag.ContinueOnError)
		subFilter := fs.String("sub", "", "按直播订阅 ID/短ID/主播名过滤")
		status := fs.String("status", "", "按状态过滤: completed | recording | failed")
		page := fs.Int("page", 1, "页码（从 1 开始）")
		limit := fs.Int("limit", 20, "每页条数")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		q := url.Values{
			"page":      {strconv.Itoa(maxInt(*page, 1))},
			"page_size": {strconv.Itoa(maxInt(*limit, 1))},
		}
		if *subFilter != "" {
			target, err := resolveLiveSubByIDOrName(client, *subFilter)
			if err != nil {
				return err
			}
			q.Set("subscription_id", strVal(target["id"]))
		}
		if *status != "" && *status != "all" {
			q.Set("status", *status)
		}
		var resp struct {
			Data           []map[string]any `json:"data"`
			Total          int              `json:"total"`
			RecordingCount int              `json:"recording_count"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/live/records", q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("历史录播（第 %d 页，共 %d 条；录制中 %d）\n", *page, resp.Total, resp.RecordingCount)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "REC_ID\tPLAT\tSTATUS\tDUR\tSIZE\tDANMU\tANCHOR")
		for _, r := range resp.Data {
			sz := int64(floatVal(r["file_size"]))
			dmFlag := "-"
			if hasDM, _ := r["has_danmu_file"].(bool); hasDM {
				dmFlag = "YES"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
				shortID(strVal(r["id"])),
				strings.ToUpper(strVal(r["platform"])),
				strVal(r["status"]),
				defaultDash(formatDurationAny(r["duration"])),
				formatBytes(sz),
				dmFlag,
				truncateRunes(strVal(r["anchor_name"]), 32),
			)
		}
		return w.Flush()

	case "delete-record", "rm-record":
		return cmdLiveRecordDelete(opts, args)

	case "pull":
		fs := flag.NewFlagSet("live pull", flag.ContinueOnError)
		outPath := fs.String("out", ".", "输出目录或文件路径")
		danmu := fs.Bool("danmu", false, "拉取弹幕原文件 (.danmu.jsonl)")
		srt := fs.Bool("srt", false, "拉取时间戳字幕 (.srt)")
		ass := fs.Bool("ass", false, "拉取导出 ASS 弹幕字幕 (.danmu.ass / .ass)")
		xml := fs.Bool("xml", false, "拉取导出 XML 弹幕 (.danmu.xml / .xml)")
		companions := fs.Bool("companions", false, "拉取该录播全部可用伴随文件（弹幕与字幕）")
		listFiles := fs.Bool("list-files", false, "仅列出该录播可用的伴随文件列表（不下载）")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl live pull <录播ID或8位短ID> [--danmu] [--srt] [--ass] [--xml] [--companions] [--list-files] [--out <目录或路径>]")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		rec, err := resolveLiveRecordByID(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullRecID := strVal(rec["id"])

		// 伴随文件查询或下载模式
		var wantedKinds []string
		if *danmu {
			wantedKinds = append(wantedKinds, "danmu")
		}
		if *srt {
			wantedKinds = append(wantedKinds, "srt")
		}
		if *ass {
			wantedKinds = append(wantedKinds, "ass")
		}
		if *xml {
			wantedKinds = append(wantedKinds, "xml")
		}

		if *listFiles || *companions || len(wantedKinds) > 0 {
			var listResp struct {
				Success    bool             `json:"success"`
				RecordID   string           `json:"record_id"`
				AnchorName string           `json:"anchor_name"`
				Files      []map[string]any `json:"files"`
			}
			if _, err := client.doJSON(http.MethodGet, "/api/live/records/"+url.PathEscape(fullRecID)+"/companion", url.Values{"kind": {"list"}}, nil, &listResp); err != nil {
				return err
			}
			if *listFiles {
				if opts.JSON {
					return printJSON(listResp)
				}
				fmt.Printf("录播伴随文件: %s (%s)，共 %d 个\n", strVal(rec["anchor_name"]), shortID(fullRecID), len(listResp.Files))
				w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
				fmt.Fprintln(w, "KIND\tSIZE\tFILENAME")
				for _, f := range listResp.Files {
					fmt.Fprintf(w, "%s\t%s\t%s\n", strVal(f["kind"]), formatBytes(int64(floatVal(f["size"]))), strVal(f["filename"]))
				}
				return w.Flush()
			}

			fileByKind := map[string]map[string]any{}
			for _, f := range listResp.Files {
				fileByKind[strVal(f["kind"])] = f
			}
			if *companions {
				wantedKinds = nil
				for _, f := range listResp.Files {
					wantedKinds = append(wantedKinds, strVal(f["kind"]))
				}
				if len(wantedKinds) == 0 {
					return fmt.Errorf("录播 %s 没有任何可用的弹幕或字幕伴随文件", shortID(fullRecID))
				}
			}

			baseOut := strings.TrimSpace(*outPath)
			if baseOut == "" {
				baseOut = "."
			}
			downloaded := make([]map[string]any, 0, len(wantedKinds))
			for _, k := range wantedKinds {
				meta, ok := fileByKind[k]
				if !ok {
					return fmt.Errorf("录播 %s 不存在 %s 伴随文件（可用 evdl live pull %s --list-files 查看）", shortID(fullRecID), k, shortID(fullRecID))
				}
				fname := strVal(meta["filename"])
				dest := baseOut
				if len(wantedKinds) > 1 {
					if err := os.MkdirAll(baseOut, 0o755); err != nil {
						return err
					}
					dest = filepath.Join(baseOut, fname)
				} else {
					if info, err := os.Stat(dest); err == nil && info.IsDir() {
						dest = filepath.Join(dest, fname)
					} else if strings.HasSuffix(dest, string(os.PathSeparator)) || dest == "." {
						dest = filepath.Join(dest, fname)
					}
				}
				sz, err := client.downloadFile("/api/live/records/"+url.PathEscape(fullRecID)+"/companion", url.Values{"kind": {k}}, dest, !opts.JSON)
				if err != nil {
					return err
				}
				downloaded = append(downloaded, map[string]any{
					"kind":       k,
					"filename":   fname,
					"local_path": dest,
					"bytes":      sz,
				})
			}
			if opts.JSON {
				return printJSON(map[string]any{
					"ok":          true,
					"record_id":   fullRecID,
					"anchor_name": strVal(rec["anchor_name"]),
					"files":       downloaded,
				})
			}
			return nil
		}

		rawPath := firstNonEmpty(rec, "converted_path", "file_path")
		if rawPath == "" {
			return errors.New("该录播记录缺少可用文件路径")
		}
		relPath := strings.TrimPrefix(rawPath, "/app/downloads/")
		relPath = strings.TrimLeft(relPath, "/")

		dest := strings.TrimSpace(*outPath)
		if dest == "" {
			dest = "."
		}
		if info, err := os.Stat(dest); err == nil && info.IsDir() {
			dest = filepath.Join(dest, filepath.Base(relPath))
		} else if strings.HasSuffix(dest, string(os.PathSeparator)) || dest == "." {
			dest = filepath.Join(dest, filepath.Base(relPath))
		}

		q := url.Values{"filename": {relPath}, "quality": {"original"}}
		size, err := client.downloadFile("/api/video/stream", q, dest, !opts.JSON)
		if err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{
				"ok":          true,
				"record_id":   fullRecID,
				"anchor_name": strVal(rec["anchor_name"]),
				"filename":    relPath,
				"local_path":  dest,
				"bytes":       size,
			})
		}
		return nil

	default:
		return fmt.Errorf("未知 live 子命令: %s（支持 status / list / add / delete / config / refresh / start / stop / records [delete] / pull）", sub)
	}
}

func cmdLiveRecordDelete(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("live records delete", flag.ContinueOnError)
	deleteFile := fs.Bool("delete-file", false, "同时删除 NAS 上的录播视频及弹幕/字幕物理文件（默认仅删数据库记录）")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() == 0 {
		return errors.New("用法: evdl live records delete <录播ID或8位短ID> [--delete-file]")
	}
	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 30*time.Second)
	rec, err := resolveLiveRecordByID(client, fs.Arg(0))
	if err != nil {
		return err
	}
	fullID := strVal(rec["id"])
	if strings.EqualFold(strVal(rec["status"]), "recording") {
		return fmt.Errorf("录播 %s (%s) 正在录制中，请先运行 evdl live stop %s 停止录制后再删除", shortID(fullID), strVal(rec["anchor_name"]), strVal(rec["anchor_name"]))
	}
	q := url.Values{"delete_file": {strconv.FormatBool(*deleteFile)}}
	var resp map[string]any
	if _, err := client.doJSON(http.MethodDelete, "/api/live/records/"+url.PathEscape(fullID), q, nil, &resp); err != nil {
		return err
	}
	if opts.JSON {
		resp["record_id"] = fullID
		resp["anchor_name"] = strVal(rec["anchor_name"])
		resp["delete_file"] = *deleteFile
		return printJSON(resp)
	}
	if *deleteFile {
		fmt.Printf("已删除录播记录及物理文件: %s (%s)\n", strVal(rec["anchor_name"]), shortID(fullID))
	} else {
		fmt.Printf("已删除录播记录（物理文件已保留）: %s (%s)\n", strVal(rec["anchor_name"]), shortID(fullID))
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

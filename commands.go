package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

func cmdLogin(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	server := fs.String("server", opts.Server, "Easy-VDL 服务地址，例如 http://192.168.31.99:5858")
	token := fs.String("token", opts.Token, "API Token 或 JWT（提供后直接绑定，无需账号密码）")
	user := fs.String("user", "", "管理员/用户账号（用于密码登录并自动签发设备 API Token）")
	password := fs.String("password", "", "登录密码（建议省略以交互密文输入）")
	nodeName := fs.String("node", opts.Node, "节点名称（默认 default，可配置多台 NAS）")
	tokenName := fs.String("token-name", "", "自动签发的设备 Token 名称（默认 cli-<主机名>）")
	expiresDays := fs.Int("expires-days", 0, "自动签发 Token 的有效期天数（0 表示永不过期）")
	jsonOut := fs.Bool("json", opts.JSON, "以 JSON 格式输出结果")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}

	opts.JSON = opts.JSON || *jsonOut
	targetNode := strings.TrimSpace(*nodeName)
	if targetNode == "" {
		targetNode = defaultNodeName
	}

	srv := normalizeServerURL(*server)
	if srv == "" {
		srv = normalizeServerURL(os.Getenv("EVDL_SERVER"))
	}
	if srv == "" {
		val, err := promptLine("Easy-VDL 服务地址 (如 http://192.168.31.99:5858): ")
		if err != nil {
			return err
		}
		srv = normalizeServerURL(val)
	}
	if srv == "" {
		return errors.New("服务地址不能为空")
	}

	tok := strings.TrimSpace(*token)
	authType := "api_token"
	resolvedTokenName := ""
	resolvedUsername := strings.TrimSpace(*user)

	if tok == "" {
		if resolvedUsername == "" {
			val, err := promptLine("用户名: ")
			if err != nil {
				return err
			}
			resolvedUsername = strings.TrimSpace(val)
		}
		pwd := *password
		if pwd == "" {
			val, err := promptPassword("密码: ")
			if err != nil {
				return err
			}
			pwd = val
		}
		if resolvedUsername == "" || pwd == "" {
			return errors.New("请提供 --token，或完整的用户名与密码")
		}

		// 1. 使用账号密码登录换取 JWT
		anonClient := newAPIClient(srv, "", 20*time.Second)
		var loginResp struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
		}
		if _, err := anonClient.doJSON(http.MethodPost, "/api/auth/login", nil, map[string]string{
			"username": resolvedUsername,
			"password": pwd,
		}, &loginResp); err != nil {
			return fmt.Errorf("账号密码登录失败: %w", err)
		}
		if loginResp.AccessToken == "" {
			return errors.New("登录响应未返回 access_token")
		}

		// 2. 自动为本机签发一张可独立管理/吊销的长期设备 API Token
		jwtClient := newAPIClient(srv, loginResp.AccessToken, 20*time.Second)
		tName := strings.TrimSpace(*tokenName)
		if tName == "" {
			host, _ := os.Hostname()
			host = strings.TrimSuffix(host, ".local")
			if host == "" {
				host = runtime.GOOS
			}
			tName = "cli-" + host
		}
		mintBody := map[string]any{"name": tName}
		if *expiresDays > 0 {
			mintBody["expires_in_days"] = *expiresDays
		}
		var minted struct {
			ID    string `json:"id"`
			Token string `json:"token"`
			Name  string `json:"name"`
		}
		if _, err := jwtClient.doJSON(http.MethodPost, "/api/auth/tokens", nil, mintBody, &minted); err == nil && minted.Token != "" {
			tok = minted.Token
			authType = "api_token"
			resolvedTokenName = minted.Name
		} else {
			// 若旧版后端不支持签发 Token，则无缝回退保存 30 天 JWT
			tok = loginResp.AccessToken
			authType = "jwt"
		}
	}

	// 3. 实测验证凭证有效性
	client := newAPIClient(srv, tok, 15*time.Second)
	var verifyResp struct {
		Valid      bool   `json:"valid"`
		IsAPIToken bool   `json:"is_api_token"`
		TokenName  string `json:"token_name"`
		Username   string `json:"username"`
	}
	if _, err := client.doJSON(http.MethodGet, "/api/auth/verify-token", nil, nil, &verifyResp); err != nil {
		// 兼容尚未升级 /api/auth/verify-token 的旧版后端：改用 /api/tasks/?limit=1 验证
		q := url.Values{"limit": {"1"}, "offset": {"0"}}
		if _, err2 := client.doJSON(http.MethodGet, "/api/tasks/", q, nil, nil); err2 != nil {
			return fmt.Errorf("凭证验证失败: %w", err)
		}
	} else {
		if verifyResp.IsAPIToken {
			authType = "api_token"
		} else {
			authType = "jwt"
		}
		if verifyResp.TokenName != "" {
			resolvedTokenName = verifyResp.TokenName
		}
		if verifyResp.Username != "" && resolvedUsername == "" {
			resolvedUsername = verifyResp.Username
		}
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	cfg.Nodes[targetNode] = NodeConfig{
		Server:    srv,
		Token:     tok,
		AuthType:  authType,
		TokenName: resolvedTokenName,
		Username:  resolvedUsername,
	}
	cfg.ActiveNode = targetNode
	if err := saveConfig(cfg); err != nil {
		return fmt.Errorf("保存配置失败: %w", err)
	}

	cfgPath, _ := getConfigPath()
	result := map[string]any{
		"ok":          true,
		"node":        targetNode,
		"server":      srv,
		"auth_type":   authType,
		"token_name":  resolvedTokenName,
		"username":    resolvedUsername,
		"config_path": cfgPath,
	}
	if opts.JSON {
		return printJSON(result)
	}
	fmt.Printf("登录成功！\n")
	fmt.Printf("  当前节点 : %s\n", targetNode)
	fmt.Printf("  服务地址 : %s\n", srv)
	fmt.Printf("  认证方式 : %s", authType)
	if resolvedTokenName != "" {
		fmt.Printf(" (%s)", resolvedTokenName)
	}
	fmt.Println()
	fmt.Printf("  配置文件 : %s\n", cfgPath)
	return nil
}

func cmdNodes(opts GlobalOptions, args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Print(`用法: evdl nodes <子命令> [选项]

子命令:
  list               列出所有已保存的 Easy-VDL 节点（默认）
  use <节点名>       切换当前默认激活节点
  remove <节点名>    删除已保存的节点配置

示例:
  evdl nodes list --json
  evdl nodes use nas-home
`)
		return nil
	}
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet("nodes", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	rest := fs.Args()

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	switch sub {
	case "list", "ls":
		if opts.JSON {
			// Mask token before printing JSON
			safeNodes := map[string]any{}
			for name, n := range cfg.Nodes {
				safeNodes[name] = map[string]any{
					"server":     n.Server,
					"auth_type":  n.AuthType,
					"token_name": n.TokenName,
					"username":   n.Username,
					"active":     name == cfg.ActiveNode,
				}
			}
			return printJSON(map[string]any{"active_node": cfg.ActiveNode, "nodes": safeNodes})
		}
		if len(cfg.Nodes) == 0 {
			fmt.Println("尚未配置任何节点，请先执行: evdl login")
			return nil
		}
		names := make([]string, 0, len(cfg.Nodes))
		for k := range cfg.Nodes {
			names = append(names, k)
		}
		sort.Strings(names)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ACTIVE\tNODE\tSERVER\tAUTH\tTOKEN_NAME")
		for _, name := range names {
			n := cfg.Nodes[name]
			mark := ""
			if name == cfg.ActiveNode {
				mark = "*"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", mark, name, n.Server, n.AuthType, n.TokenName)
		}
		return w.Flush()

	case "use":
		if len(rest) == 0 {
			return errors.New("用法: evdl nodes use <节点名>")
		}
		name := rest[0]
		if _, ok := cfg.Nodes[name]; !ok {
			return fmt.Errorf("节点 %q 不存在", name)
		}
		cfg.ActiveNode = name
		if err := saveConfig(cfg); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"ok": true, "active_node": name})
		}
		fmt.Printf("已切换当前节点为: %s (%s)\n", name, cfg.Nodes[name].Server)
		return nil

	case "remove", "rm", "delete":
		if len(rest) == 0 {
			return errors.New("用法: evdl nodes remove <节点名>")
		}
		name := rest[0]
		if _, ok := cfg.Nodes[name]; !ok {
			return fmt.Errorf("节点 %q 不存在", name)
		}
		delete(cfg.Nodes, name)
		if cfg.ActiveNode == name {
			cfg.ActiveNode = ""
			for k := range cfg.Nodes {
				cfg.ActiveNode = k
				break
			}
		}
		if err := saveConfig(cfg); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(map[string]any{"ok": true, "removed": name, "active_node": cfg.ActiveNode})
		}
		fmt.Printf("已移除节点: %s\n", name)
		return nil

	default:
		return fmt.Errorf("未知 nodes 子命令: %s（支持 list / use / remove）", sub)
	}
}

func cmdWhoami(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("whoami", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	server, token, nodeName, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 15*time.Second)
	var data map[string]any
	if _, err := client.doJSON(http.MethodGet, "/api/auth/verify-token", nil, nil, &data); err != nil {
		return err
	}
	data["node"] = nodeName
	data["server"] = server
	if opts.JSON {
		return printJSON(data)
	}
	fmt.Printf("节点     : %s\n", nodeName)
	fmt.Printf("服务地址 : %s\n", server)
	fmt.Printf("身份     : %v\n", data["username"])
	if isTok, _ := data["is_api_token"].(bool); isTok {
		fmt.Printf("凭证类型 : API Token (%v)\n", data["token_name"])
		if exp := strVal(data["expires_at"]); exp != "" {
			fmt.Printf("过期时间 : %s\n", exp)
		} else {
			fmt.Printf("过期时间 : 永不过期\n")
		}
	} else {
		fmt.Printf("凭证类型 : JWT (管理员=%v)\n", data["is_admin"])
	}
	return nil
}

func cmdStatus(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut

	server, token, nodeName, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 15*time.Second)

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		healthData  map[string]any
		versionData map[string]any
		patchData   map[string]any
		gpuData     map[string]any
		queueData   map[string]any
		firstErr    error
	)

	fetch := func(path string, target *map[string]any, required bool) {
		defer wg.Done()
		var m map[string]any
		_, err := client.doJSON(http.MethodGet, path, nil, nil, &m)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			if required && firstErr == nil {
				firstErr = err
			}
			return
		}
		*target = m
	}

	wg.Add(5)
	go fetch("/api/system/health", &healthData, true)
	go fetch("/api/build-version", &versionData, false)
	go fetch("/api/system/hotpatch/status", &patchData, false)
	go fetch("/api/system/gpu-stats", &gpuData, false)
	go fetch("/api/system/queue-status", &queueData, false)
	wg.Wait()

	if firstErr != nil {
		return firstErr
	}

	combined := map[string]any{
		"node":     nodeName,
		"server":   server,
		"health":   healthData,
		"version":  versionData,
		"hotpatch": patchData,
		"gpu":      gpuData,
		"queue":    queueData,
	}
	if upd := getCachedUpdateInfo(); upd != nil {
		combined["cli_update"] = upd
	}
	if opts.JSON {
		return printJSON(combined)
	}

	fmt.Printf("节点     : %s (%s)\n", nodeName, server)
	fmt.Printf("健康状态 : %s\n", strVal(healthData["status"]))
	if versionData != nil {
		fmt.Printf("运行版本 : %s (基石: %s, 热更激活: %v)\n",
			strVal(versionData["version"]),
			strVal(versionData["base_version"]),
			versionData["is_hotpatch_active"],
		)
	}
	if patchData != nil {
		fmt.Printf("活跃任务 : 下载中=%v  直播录制中=%v\n",
			patchData["active_downloads"],
			patchData["active_live_records"],
		)
	}
	if gpuData != nil {
		if summary, ok := gpuData["summary"].(map[string]any); ok {
			fmt.Printf("显卡转码 : has_gpu=%v  vendors=%v  backends=%v\n",
				summary["has_gpu"],
				summary["vendors"],
				summary["transcode_backends"],
			)
		}
	}
	return nil
}

func sniffParseEndpoint(platform string) string {
	switch platform {
	case "douyin":
		return "/api/dyd/parse"
	case "xiaohongshu":
		return "/api/xhs/parse"
	case "kuaishou":
		return "/api/kuaishou/parse"
	case "netease":
		return "/api/netease/parse"
	default:
		return "/api/universal/parse"
	}
}

func cmdParse(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("parse", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	rest := fs.Args()
	if len(rest) == 0 {
		return errors.New("用法: evdl parse <视频/图集链接或分享文案>")
	}
	rawInput := strings.Join(rest, " ")
	cleanURL, platform, _, err := sniffURLAndRoute(rawInput)
	if err != nil {
		return err
	}
	parsePath := sniffParseEndpoint(platform)

	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 90*time.Second)
	var resp map[string]any
	if _, err := client.doJSON(http.MethodPost, parsePath, nil, map[string]any{
		"url": cleanURL,
	}, &resp); err != nil {
		return err
	}
	if succ, ok := resp["success"].(bool); ok && !succ {
		return fmt.Errorf("解析失败 [%s]: %s", platform, firstNonEmpty(resp, "error", "detail", "message"))
	}
	if opts.JSON {
		resp["_platform"] = platform
		resp["_endpoint"] = parsePath
		resp["_clean_url"] = cleanURL
		return printJSON(resp)
	}
	view := resp
	if d, ok := resp["data"].(map[string]any); ok {
		view = d
	}
	fmt.Printf("平台     : %s (%s)\n", strings.ToUpper(platform), parsePath)
	fmt.Printf("标题     : %s\n", firstNonEmpty(view, "title", "desc", "name"))
	if author := firstNonEmpty(view, "author", "uploader", "nickname", "author_name"); author != "" {
		fmt.Printf("作者     : %s\n", author)
	}
	if dur := formatDurationAny(view["duration"]); dur != "" {
		fmt.Printf("时长     : %s\n", dur)
	}
	if res := firstNonEmpty(view, "resolution"); res != "" {
		fmt.Printf("分辨率   : %s\n", res)
	}
	if direct := firstNonEmpty(view, "video_url", "direct_url", "play_url", "url"); direct != "" {
		fmt.Printf("直链     : %s\n", direct)
	}
	return nil
}

var (
	reExtractURL        = regexp.MustCompile(`(?i)https?://[a-zA-Z0-9\-._~:/?#\[\]@!$&*+,;%=]+`)
	reExtractNoProtoURL = regexp.MustCompile(`(?i)(?:^|[^\w/])((?:v\.douyin\.com|xhslink\.com|xhslink\.cn|b23\.tv|youtu\.be|163cn\.tv|t\.co|[a-zA-Z0-9.-]+\.(?:douyin\.com|xiaohongshu\.com|bilibili\.com|youtube\.com|tiktok\.com|kuaishou\.com|x\.com|twitter\.com|instagram\.com|163\.com))/[a-zA-Z0-9\-._~:/?#\[\]@!$&*+,;%=]+)`)
)

func sniffURLAndRoute(rawInput string) (cleanURL string, platform string, apiPath string, err error) {
	text := strings.TrimSpace(rawInput)
	if text == "" {
		return "", "", "", errors.New("链接不能为空")
	}
	if m := reExtractURL.FindString(text); m != "" {
		cleanURL = m
	} else if m := reExtractNoProtoURL.FindStringSubmatch(text); len(m) >= 2 {
		cleanURL = "https://" + m[1]
	} else {
		cleanURL = text
	}
	cleanURL = strings.TrimRight(cleanURL, ".,;:!?)]}，。！？、；）】》”’\"'")
	lower := strings.ToLower(cleanURL)

	switch {
	case strings.Contains(lower, "douyin.com") || strings.Contains(lower, "iesdouyin.com"):
		return cleanURL, "douyin", "/api/dyd/download", nil
	case strings.Contains(lower, "xiaohongshu.com") || strings.Contains(lower, "xhslink.com") || strings.Contains(lower, "xhslink.cn"):
		return cleanURL, "xiaohongshu", "/api/xhs/download", nil
	case strings.Contains(lower, "bilibili.com") || strings.Contains(lower, "b23.tv"):
		return cleanURL, "bilibili", "/api/ytd/download", nil
	case strings.Contains(lower, "youtube.com") || strings.Contains(lower, "youtu.be"):
		return cleanURL, "youtube", "/api/ytd/download", nil
	case strings.Contains(lower, "tiktok.com"):
		return cleanURL, "tiktok", "/api/subscribe/tiktok/download", nil
	case strings.Contains(lower, "kuaishou.com") || strings.Contains(lower, "gifshow.com") || strings.Contains(lower, "chenzhongtech.com"):
		return cleanURL, "kuaishou", "/api/kuaishou/download", nil
	case strings.Contains(lower, "instagram.com") || strings.Contains(lower, "instagr.am"):
		return cleanURL, "instagram", "/api/instagram/download", nil
	case strings.Contains(lower, "x.com") || strings.Contains(lower, "twitter.com") || strings.Contains(lower, "t.co/"):
		return cleanURL, "x", "/api/x/download", nil
	case strings.Contains(lower, "163.com") || strings.Contains(lower, "163cn.tv"):
		return cleanURL, "netease", "/api/netease/download", nil
	default:
		return cleanURL, "universal", "/api/universal/ytdlp-download", nil
	}
}

func cmdDownload(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	formatID := fs.String("format", "", "指定清晰度/格式 ID（可选，如 best / audio / 1080p）")
	genNFO := fs.Bool("nfo", false, "同时生成 Emby/Jellyfin NFO 刮削文件")
	watch := fs.Bool("watch", false, "等待并跟踪服务器下载进度直到完成")
	pull := fs.Bool("pull", false, "下载完成后自动拉取文件到本地目录（隐含 --watch）")
	outDir := fs.String("out", ".", "本地保存目录或路径（配合 --pull 使用）")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	rest := fs.Args()
	if len(rest) == 0 {
		return errors.New("用法: evdl download <链接或分享文案> [--watch] [--pull] [--out <目录>] [--format <id>] [--nfo]")
	}
	rawInput := strings.Join(rest, " ")
	cleanURL, platform, apiPath, err := sniffURLAndRoute(rawInput)
	if err != nil {
		return err
	}
	if *pull {
		*watch = true
	}

	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 90*time.Second)

	payload := map[string]any{
		"url": cleanURL,
	}
	if *formatID != "" {
		payload["format_id"] = *formatID
	} else if platform == "universal" {
		payload["format_id"] = "best"
	} else if platform == "netease" {
		payload["format_id"] = "standard"
	}
	if *genNFO {
		payload["generate_nfo"] = true
	}

	var resp map[string]any
	if _, err := client.doJSON(http.MethodPost, apiPath, nil, payload, &resp); err != nil {
		return err
	}
	if succ, ok := resp["success"].(bool); ok && !succ {
		return fmt.Errorf("提交下载被拒绝: %s", firstNonEmpty(resp, "error", "detail", "message"))
	}
	if errStr := strings.TrimSpace(strVal(resp["error"])); errStr != "" {
		return fmt.Errorf("提交下载失败: %s", errStr)
	}

	taskID := firstNonEmpty(resp, "task_id", "taskId", "id")
	if taskID == "" {
		if dataMap, ok := resp["data"].(map[string]any); ok {
			taskID = firstNonEmpty(dataMap, "task_id", "taskId", "id")
		}
	}
	if !*watch || taskID == "" {
		if opts.JSON {
			resp["platform"] = platform
			resp["endpoint"] = apiPath
			resp["clean_url"] = cleanURL
			return printJSON(resp)
		}
		fmt.Printf("已提交下载任务 [%s]\n", strings.ToUpper(platform))
		if taskID != "" {
			fmt.Printf("  任务 ID : %s\n", taskID)
		}
		if msg := firstNonEmpty(resp, "message", "status"); msg != "" {
			fmt.Printf("  状态    : %s\n", msg)
		}
		return nil
	}

	task, err := watchTask(client, taskID, !opts.JSON)
	if err != nil {
		return err
	}

	var pulledInfo map[string]any
	if *pull {
		info, err := pullResolvedTask(client, task, *outDir, !opts.JSON)
		if err != nil {
			return err
		}
		pulledInfo = info
	}

	if opts.JSON {
		out := map[string]any{
			"ok":       true,
			"platform": platform,
			"task":     task,
		}
		if pulledInfo != nil {
			out["local_path"] = pulledInfo["local_path"]
			out["bytes"] = pulledInfo["bytes"]
			out["is_gallery"] = pulledInfo["is_gallery"]
		}
		return printJSON(out)
	}
	fmt.Printf("任务完成: %s\n", taskID)
	if fn := strVal(task["filename"]); fn != "" {
		fmt.Printf("  NAS 路径 : %s\n", fn)
	}
	if res := strVal(task["resolution"]); res != "" {
		fmt.Printf("  规格     : %s %s\n", res, formatDurationAny(task["duration"]))
	}
	if pulledInfo != nil {
		fmt.Printf("  本地文件 : %s (%s)\n", pulledInfo["local_path"], formatBytes(pulledInfo["bytes"].(int64)))
	}
	return nil
}

func resolveTaskByIDOrPrefix(client *APIClient, idOrPrefix string) (map[string]any, error) {
	idOrPrefix = strings.TrimSpace(idOrPrefix)
	if idOrPrefix == "" {
		return nil, errors.New("任务 ID 不能为空")
	}
	var task map[string]any
	_, err := client.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(idOrPrefix), nil, nil, &task)
	if err == nil {
		return task, nil
	}
	// 兼容旧版后端不支持前缀查询：从近期任务列表中做本地前缀匹配
	if len(idOrPrefix) >= 6 && len(idOrPrefix) < 36 {
		q := url.Values{"limit": {"100"}, "offset": {"0"}}
		var listResp struct {
			Tasks []map[string]any `json:"tasks"`
		}
		if _, err2 := client.doJSON(http.MethodGet, "/api/tasks/", q, nil, &listResp); err2 == nil {
			var matched []map[string]any
			lowerPrefix := strings.ToLower(idOrPrefix)
			for _, t := range listResp.Tasks {
				if strings.HasPrefix(strings.ToLower(strVal(t["id"])), lowerPrefix) {
					matched = append(matched, t)
				}
			}
			if len(matched) == 1 {
				return matched[0], nil
			}
			if len(matched) > 1 {
				return nil, fmt.Errorf("短 ID %q 匹配到 %d 条任务，请提供更长 ID", idOrPrefix, len(matched))
			}
		}
	}
	return nil, err
}

func isGalleryTask(task map[string]any) bool {
	fn := strings.TrimSpace(strVal(task["filename"]))
	if strings.HasSuffix(fn, "/") {
		return true
	}
	td := strVal(task["task_type_display"])
	if strings.Contains(td, "图集") || strings.Contains(td, "相册") {
		return true
	}
	return false
}

func pullResolvedTask(client *APIClient, task map[string]any, outPath string, showProgress bool) (map[string]any, error) {
	fullID := strVal(task["id"])
	filename := strings.TrimSpace(strVal(task["filename"]))
	if filename == "" {
		return nil, errors.New("该任务缺少 filename（可能尚未下载完成），无法拉取")
	}
	gallery := isGalleryTask(task)

	var defaultName string
	if gallery {
		cleanDir := strings.TrimRight(filename, "/")
		base := filepath.Base(cleanDir)
		if base == "" || base == "." || base == "/" {
			base = "gallery_" + shortID(fullID)
		}
		defaultName = base + ".zip"
	} else {
		defaultName = filepath.Base(filename)
	}

	dest := strings.TrimSpace(outPath)
	if dest == "" {
		dest = "."
	}
	if info, err := os.Stat(dest); err == nil && info.IsDir() {
		dest = filepath.Join(dest, defaultName)
	} else if strings.HasSuffix(dest, string(os.PathSeparator)) || dest == "." {
		dest = filepath.Join(dest, defaultName)
	}

	var size int64
	var err error
	if gallery {
		size, err = client.downloadFile("/api/tasks/"+url.PathEscape(fullID)+"/download-gallery", nil, dest, showProgress)
	} else {
		q := url.Values{"filename": {filename}, "quality": {"original"}}
		size, err = client.downloadFile("/api/video/stream", q, dest, showProgress)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"ok":         true,
		"task_id":    fullID,
		"filename":   filename,
		"is_gallery": gallery,
		"local_path": dest,
		"bytes":      size,
	}, nil
}

func cmdPull(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("pull", flag.ContinueOnError)
	outPath := fs.String("out", ".", "输出目录或完整文件路径")
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if fs.NArg() == 0 {
		return errors.New("用法: evdl pull <完整ID或8位短ID> [--out <目录或路径>]")
	}

	server, token, _, err := resolveConnection(opts)
	if err != nil {
		return err
	}
	client := newAPIClient(server, token, 30*time.Second)
	task, err := resolveTaskByIDOrPrefix(client, fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := pullResolvedTask(client, task, *outPath, !opts.JSON)
	if err != nil {
		return err
	}
	if opts.JSON {
		return printJSON(res)
	}
	return nil
}

func watchTask(client *APIClient, taskID string, showProgress bool) (map[string]any, error) {
	for {
		var task map[string]any
		if _, err := client.doJSON(http.MethodGet, "/api/tasks/"+url.PathEscape(taskID), nil, nil, &task); err != nil {
			return nil, err
		}
		st := strings.ToUpper(strVal(task["status"]))
		prog := floatVal(task["progress"])
		if showProgress {
			fmt.Fprintf(os.Stderr, "\r任务 %s | 状态: %-11s | 进度: %5.1f%%   ", shortID(taskID), st, prog)
		}
		switch st {
		case "COMPLETED":
			if showProgress {
				fmt.Fprintln(os.Stderr)
			}
			return task, nil
		case "ERROR", "FAILED", "CANCELLED":
			if showProgress {
				fmt.Fprintln(os.Stderr)
			}
			return task, fmt.Errorf("任务终止 (%s): %s", st, strVal(task["error_message"]))
		}
		time.Sleep(1500 * time.Millisecond)
	}
}

func cmdTasks(opts GlobalOptions, args []string) error {
	if len(args) > 0 && isHelpArg(args[0]) {
		fmt.Print(`用法: evdl tasks <子命令> [参数] [选项]

子命令:
  list               分页检索下载历史（--status active|completed|error --platform --author --search --limit）
  get <ID或短ID>     查看单条任务完整 JSON 详情
  cancel <ID或短ID>  取消进行中或排队中的下载任务（清临时文件，保留 CANCELLED 记录）
  retry <ID或短ID>   重试失败或已取消的任务
  delete <ID或短ID>  删除任务记录（默认连删 NAS 文件，加 --keep-file 仅删记录）
  pull <ID或短ID>    拉取已完成视频/音频或图集 ZIP 到本机（--out <目录>）

提示: 运行 evdl tasks <子命令> --help 查看详细参数。
示例:
  evdl tasks list --limit 10 --status completed --json
  evdl tasks cancel 5cc65aca --json
  evdl tasks pull 5cc65aca --out ./downloads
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
		fs := flag.NewFlagSet("tasks list", flag.ContinueOnError)
		limit := fs.Int("limit", 20, "每页条数")
		page := fs.Int("page", 1, "页码（从 1 开始）")
		status := fs.String("status", "", "状态筛选: active | completed | error")
		platform := fs.String("platform", "", "平台筛选: douyin | youtube | bilibili | xiaohongshu | tiktok ...")
		author := fs.String("author", "", "按博主昵称筛选")
		search := fs.String("search", "", "关键词搜索")
		manual := fs.Bool("manual", false, "仅看手动下载")
		orphan := fs.Bool("orphan", false, "仅看孤儿任务")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut

		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		if *page < 1 {
			*page = 1
		}
		q := url.Values{
			"limit":  {strconv.Itoa(*limit)},
			"offset": {strconv.Itoa((*page - 1) * (*limit))},
		}
		if *status != "" && *status != "all" {
			q.Set("status", *status)
		}
		if *platform != "" && *platform != "all" {
			q.Set("platform", *platform)
		}
		if *author != "" {
			q.Set("author_name", *author)
		}
		if *search != "" {
			q.Set("query", *search)
		}
		if *manual {
			q.Set("manual_only", "true")
		}
		if *orphan {
			q.Set("orphan_only", "true")
		}

		client := newAPIClient(server, token, 30*time.Second)
		var resp struct {
			Tasks []map[string]any `json:"tasks"`
			Total int              `json:"total"`
		}
		if _, err := client.doJSON(http.MethodGet, "/api/tasks/", q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("下载任务（第 %d 页，共 %d 条）\n", *page, resp.Total)
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tPLAT\tSTATUS\tRES\tDUR\tFILE")
		for _, t := range resp.Tasks {
			fn := filepath.Base(strVal(t["filename"]))
			if fn == "." || fn == "" {
				fn = strVal(t["url"])
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
				shortID(strVal(t["id"])),
				strings.ToUpper(strVal(t["source"])),
				strVal(t["status"]),
				defaultDash(strVal(t["resolution"])),
				defaultDash(formatDurationAny(t["duration"])),
				truncateRunes(fn, 48),
			)
		}
		return w.Flush()

	case "get":
		fs := flag.NewFlagSet("tasks get", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl tasks get <完整ID或8位短ID>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 20*time.Second)
		task, err := resolveTaskByIDOrPrefix(client, fs.Arg(0))
		if err != nil {
			return err
		}
		return printJSON(task)

	case "cancel", "stop":
		fs := flag.NewFlagSet("tasks cancel", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl tasks cancel <完整ID或8位短ID>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		task, err := resolveTaskByIDOrPrefix(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(task["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(fullID)+"/cancel", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已取消下载任务: %s (%s)\n", shortID(fullID), strVal(task["title"]))
		return nil

	case "retry":
		fs := flag.NewFlagSet("tasks retry", flag.ContinueOnError)
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl tasks retry <完整ID或8位短ID>")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		task, err := resolveTaskByIDOrPrefix(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(task["id"])
		var resp map[string]any
		if _, err := client.doJSON(http.MethodPost, "/api/tasks/"+url.PathEscape(fullID)+"/retry", nil, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已重新提交重试: %s\n", fullID)
		return nil

	case "delete", "rm":
		fs := flag.NewFlagSet("tasks delete", flag.ContinueOnError)
		keepFile := fs.Bool("keep-file", false, "仅删记录，保留 NAS 物理文件")
		jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
		if err := parseFlagsFlexible(fs, args); err != nil {
			return err
		}
		opts.JSON = opts.JSON || *jsonOut
		if fs.NArg() == 0 {
			return errors.New("用法: evdl tasks delete <完整ID或8位短ID> [--keep-file]")
		}
		server, token, _, err := resolveConnection(opts)
		if err != nil {
			return err
		}
		client := newAPIClient(server, token, 30*time.Second)
		task, err := resolveTaskByIDOrPrefix(client, fs.Arg(0))
		if err != nil {
			return err
		}
		fullID := strVal(task["id"])
		q := url.Values{}
		if *keepFile {
			q.Set("delete_file", "false")
		} else {
			q.Set("delete_file", "true")
		}
		var resp map[string]any
		if _, err := client.doJSON(http.MethodDelete, "/api/tasks/"+url.PathEscape(fullID)+"/", q, nil, &resp); err != nil {
			return err
		}
		if opts.JSON {
			return printJSON(resp)
		}
		fmt.Printf("已删除任务: %s\n", fullID)
		return nil

	case "pull":
		return cmdPull(opts, args)

	default:
		return fmt.Errorf("未知 tasks 子命令: %s（支持 list / get / cancel / retry / delete / pull）", sub)
	}
}

// parseFlagsFlexible allows flags to appear either before or after positional arguments
// (e.g. both `evdl download --watch <url>` and `evdl download <url> --watch --json`).
func parseFlagsFlexible(fs *flag.FlagSet, args []string) error {
	boolFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			boolFlags[f.Name] = true
		}
	})

	var flagsPart []string
	var posPart []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			posPart = append(posPart, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				flagsPart = append(flagsPart, a)
				continue
			}
			flagsPart = append(flagsPart, a)
			if !boolFlags[name] && i+1 < len(args) {
				i++
				flagsPart = append(flagsPart, args[i])
			}
		} else {
			posPart = append(posPart, a)
		}
	}
	return fs.Parse(append(flagsPart, posPart...))
}

// --- helpers ---

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func promptLine(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptPassword(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	if runtime.GOOS != "windows" {
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			defer tty.Close()
			off := exec.Command("stty", "-echo")
			off.Stdin = tty
			_ = off.Run()
			defer func() {
				on := exec.Command("stty", "echo")
				on.Stdin = tty
				_ = on.Run()
				fmt.Fprintln(os.Stderr)
			}()
			reader := bufio.NewReader(tty)
			line, err := reader.ReadString('\n')
			if err != nil && len(line) == 0 {
				return "", err
			}
			return strings.TrimRight(line, "\r\n"), nil
		}
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func strVal(v any) string {
	if v == nil {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	default:
		return fmt.Sprintf("%v", t)
	}
}

func floatVal(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	default:
		return 0
	}
}

func intVal(v any) int {
	switch t := v.(type) {
	case int:
		return t
	case int64:
		return int(t)
	case float64:
		return int(t)
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(t))
		if err == nil {
			return i
		}
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return int(f)
	default:
		return 0
	}
}

func firstNonEmpty(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := strings.TrimSpace(strVal(m[k])); s != "" {
			return s
		}
	}
	return ""
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func defaultDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}

func formatDurationAny(v any) string {
	sec := int(floatVal(v) + 0.5)
	if sec <= 0 {
		return ""
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%02d:%02d", m, s)
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

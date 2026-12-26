package main

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"
	"strings"
)

//go:embed SKILL.md
var embeddedSkillMD string

var (
	cliVersion = "0.2.9"
	cliCommit  = "dev"
)

type GlobalOptions struct {
	Server string
	Token  string
	Node   string
	JSON   bool
}

func main() {
	opts, subcmd, rest := parseGlobalFlags(os.Args[1:])
	if subcmd == "" || subcmd == "-h" || subcmd == "--help" {
		printUsage()
		return
	}
	if subcmd == "help" {
		if len(rest) == 0 {
			printUsage()
			return
		}
		// 支持 `evdl help subs` / `evdl help live` / `evdl help tasks` / `evdl help live config`
		subcmd = rest[0]
		rest = append(rest[1:], "--help")
	}

	updateCh := startBackgroundUpdateCheck(subcmd)

	var err error
	switch subcmd {
	case "login":
		err = cmdLogin(opts, rest)
	case "nodes":
		err = cmdNodes(opts, rest)
	case "whoami":
		err = cmdWhoami(opts, rest)
	case "status":
		err = cmdStatus(opts, rest)
	case "parse":
		err = cmdParse(opts, rest)
	case "download", "dl":
		err = cmdDownload(opts, rest)
	case "pull":
		err = cmdPull(opts, rest)
	case "snapshot", "snap":
		err = cmdSnapshot(opts, rest)
	case "stream-url":
		err = cmdStreamURL(opts, rest)
	case "tasks":
		err = cmdTasks(opts, rest)
	case "subs", "sub":
		err = cmdSubs(opts, rest)
	case "live":
		err = cmdLive(opts, rest)
	case "highlights", "highlight", "hl":
		err = cmdHighlights(opts, rest)
	case "skill", "guide", "manual":
		err = cmdSkill(opts, rest)
	case "upgrade", "update":
		err = cmdUpgrade(opts, rest)
	case "version", "-v", "--version":
		if opts.JSON {
			out := map[string]any{
				"version": cliVersion,
				"commit":  cliCommit,
				"os":      runtime.GOOS,
				"arch":    runtime.GOARCH,
			}
			if upd := getCachedUpdateInfo(); upd != nil {
				out["cli_update"] = upd
			}
			err = printJSON(out)
		} else {
			fmt.Printf("evdl %s (%s %s/%s)\n", cliVersion, cliCommit, runtime.GOOS, runtime.GOARCH)
		}
	default:
		err = fmt.Errorf("未知命令: %s（运行 evdl --help 查看用法）", subcmd)
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		if opts.JSON {
			_ = printJSON(map[string]any{"ok": false, "error": err.Error()})
		} else {
			fmt.Fprintf(os.Stderr, "错误: %s\n", err.Error())
		}
		os.Exit(1)
	}

	finishUpdateNotice(updateCh)
}

func isHelpArg(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "help"
}

func cmdSkill(opts GlobalOptions, args []string) error {
	fs := flag.NewFlagSet("skill", flag.ContinueOnError)
	jsonOut := fs.Bool("json", opts.JSON, "JSON 输出")
	if err := parseFlagsFlexible(fs, args); err != nil {
		return err
	}
	opts.JSON = opts.JSON || *jsonOut
	if opts.JSON {
		return printJSON(map[string]any{
			"version": cliVersion,
			"commit":  cliCommit,
			"skill":   embeddedSkillMD,
		})
	}
	fmt.Print(embeddedSkillMD)
	if !strings.HasSuffix(embeddedSkillMD, "\n") {
		fmt.Println()
	}
	return nil
}

func parseGlobalFlags(args []string) (GlobalOptions, string, []string) {
	var opts GlobalOptions
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--json":
			opts.JSON = true
			i++
		case a == "--server" && i+1 < len(args):
			opts.Server = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--server="):
			opts.Server = strings.TrimPrefix(a, "--server=")
			i++
		case a == "--token" && i+1 < len(args):
			opts.Token = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--token="):
			opts.Token = strings.TrimPrefix(a, "--token=")
			i++
		case a == "--node" && i+1 < len(args):
			opts.Node = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--node="):
			opts.Node = strings.TrimPrefix(a, "--node=")
			i++
		default:
			return opts, a, args[i+1:]
		}
	}
	return opts, "", nil
}

func printUsage() {
	fmt.Printf(`evdl %s - Easy-VDL 官方轻量命令行工具（面向终端用户与 AI Agent）

用法:
  evdl [全局选项] <命令> [参数]

全局选项:
  --server <URL>    覆盖服务地址（也可通过环境变量 EVDL_SERVER 设置）
  --token <TOKEN>   覆盖 API Token / JWT（也可通过环境变量 EVDL_TOKEN 设置）
  --node <NAME>     指定已保存的节点名（默认使用当前激活节点）
  --json            以结构化 JSON 输出（推荐供脚本与 AI Agent 解析）

核心命令:
  login             登录绑定（支持 --token 直连，或账号密码自动签发设备 API Token）
  nodes             管理多台 NAS 节点（list | use <name> | remove <name>）
  whoami            校验当前凭证身份、Token 名称与服务连通性
  status            查看 Easy-VDL 运行版本、健康度、活跃任务与显卡状态
  parse <url>       解析视频/图集元数据与直链
  download <url>    提交全平台下载（自动识别分享文案，--watch 跟踪，--pull 下完拉回本机）
  pull <id>         从历史记录拉取视频/音频或图集 ZIP 到本机（支持 8 位短 ID）
  snapshot <id>     服务端原地高速抽帧（零下载整片，支持 --at / --count / --grid 分镜宫格）
  stream-url <id>   获取带 Range 支持的在线播放/远程抽帧流地址
  tasks             下载中心（list | get <id> | cancel <id> | retry <id> | delete <id> | pull <id>）
  subs              视频订阅（list | add | delete | config | check | sync | batch-download | batch-status | batch-cancel | retry | videos | download | pull）
  live              直播订阅与录播（status | list | add | delete | config | refresh | start | stop | records [delete] | pull [--danmu|--srt|--ass|--xml]）
  highlights        AI 高光切片（streamers | records | analyze --watch | status | cancel | segments | export | pull）
  skill             输出内嵌的完整 AI Agent 使用手册（SKILL.md，离线可读）
  upgrade           检查并手动一键升级 CLI（--check 仅检查，绝不后台静默更新）
  version           显示 CLI 版本信息

深入帮助:
  evdl <命令> --help             查看该模块全部子命令与示例（如 evdl subs --help / evdl live --help）
  evdl <命令> <子命令> --help    查看具体参数与默认值（如 evdl live config --help）
  evdl skill                     一键输出 AI Agent 自学完整手册

快速上手:
  evdl login --server http://192.168.1.100:888 --token <API_TOKEN>
  evdl login --server http://192.168.1.100:888 --user admin
  evdl download "https://v.douyin.com/xxxx/" --watch --pull
  evdl tasks --limit 10 --json
`, cliVersion)
}

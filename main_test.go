package main

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateSidecarLaunch(t *testing.T) {
	for _, test := range []struct {
		name       string
		address    string
		host       string
		watchStdin bool
		printAddr  bool
		valid      bool
	}{
		{"默认启动", "127.0.0.1:0", "", false, false, false},
		{"缺少输入监控", "127.0.0.1:18060", "/app/studio", false, true, false},
		{"缺少地址回报", "127.0.0.1:18060", "/app/studio", true, false, false},
		{"空宿主", "127.0.0.1:18060", "  ", true, true, false},
		{"通配监听", ":18060", "/app/studio", true, true, false},
		{"公网监听", "0.0.0.0:18060", "/app/studio", true, true, false},
		{"局域网监听", "192.168.1.1:18060", "/app/studio", true, true, false},
		{"IPv6通配监听", "[::]:18060", "/app/studio", true, true, false},
		{"非法地址", "127.0.0.1", "/app/studio", true, true, false},
		{"命名端口", "127.0.0.1:http", "/app/studio", true, true, false},
		{"越界端口", "127.0.0.1:65536", "/app/studio", true, true, false},
		{"负端口", "127.0.0.1:-1", "/app/studio", true, true, false},
		{"固定端口", "127.0.0.1:18060", "/app/studio", true, true, true},
		{"随机端口", "127.0.0.1:0", "/app/studio", true, true, true},
		{"IPv6回环", "[::1]:0", "/app/studio", true, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateSidecarLaunch(test.address, test.host, test.watchStdin, test.printAddr)
			if test.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

// TestMainRejectsStandaloneBeforeInitialization 验证拒绝启动时不创建数据或准备浏览器。
func TestMainRejectsStandaloneBeforeInitialization(t *testing.T) {
	if mode := os.Getenv("XHS_STUDIO_MAIN_TEST"); mode != "" {
		os.Args = []string{"xiaohongshu-studio"}
		switch mode {
		case "public":
			os.Args = append(os.Args, "-port", "0.0.0.0:18060", "-watch-stdin", "-print-addr", "-desktop-host", "/app/studio")
		case "installer":
			os.Args = append(os.Args, "--install-desktop-update")
		}
		main()
		return
	}
	for _, test := range []struct {
		mode    string
		message string
	}{
		{"standalone", "仅支持由桌面客户端托管启动"},
		{"public", "桌面后端只允许监听本机回环地址"},
		{"installer", "缺少桌面更新任务文件"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(os.Args[0], "-test.run=^TestMainRejectsStandaloneBeforeInitialization$")
			cmd.Env = append(os.Environ(), "XHS_STUDIO_MAIN_TEST="+test.mode)
			cmd.Dir = dir
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			require.Contains(t, string(output), test.message)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			require.Empty(t, entries, "拒绝启动不应创建任何应用数据")
		})
	}
}

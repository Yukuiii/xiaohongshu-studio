package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/Yukuiii/xiaohongshu-studio/accounts"
	"github.com/Yukuiii/xiaohongshu-studio/browser"
	"github.com/Yukuiii/xiaohongshu-studio/configs"
	"github.com/Yukuiii/xiaohongshu-studio/datadir"
	"github.com/Yukuiii/xiaohongshu-studio/db"
	"github.com/Yukuiii/xiaohongshu-studio/internal/appupdate"
	"github.com/sirupsen/logrus"
)

// version 构建版本号，发布时通过 -ldflags "-X main.version=vX.Y.Z" 注入。
var version = "dev"

func defaultDBPath() string {
	return datadir.Path("studio.db")
}

// watchReaderEOF 在输入流结束或出错时触发取消，用于父进程退出后自动收尾。
func watchReaderEOF(r io.Reader, cancel context.CancelFunc) {
	_, _ = io.Copy(io.Discard, r)
	cancel()
}

// validateSidecarLaunch 限制桌面后端启动方式，不作为宿主身份认证。
func validateSidecarLaunch(address, host string, watchStdin, printAddr bool) error {
	if strings.TrimSpace(host) == "" || !watchStdin || !printAddr {
		return fmt.Errorf("仅支持由桌面客户端托管启动，请打开红薯创作台应用")
	}
	ip, port, err := net.SplitHostPort(address)
	if err != nil || !net.ParseIP(ip).IsLoopback() {
		return fmt.Errorf("桌面后端只允许监听本机回环地址")
	}
	number, err := strconv.Atoi(port)
	if err != nil || number < 0 || number > 65535 {
		return fmt.Errorf("桌面后端监听端口无效")
	}
	return nil
}

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--install-desktop-update" {
		if len(os.Args) != 3 {
			logrus.Fatal("缺少桌面更新任务文件")
		}
		if err := appupdate.RunInstaller(os.Args[2]); err != nil {
			logrus.Fatal(err)
		}
		return
	}

	var (
		port        string
		watchStdin  bool
		printAddr   bool
		desktopHost string
		installer   string
	)
	flag.StringVar(&port, "port", "127.0.0.1:0", "桌面后端回环监听地址")
	flag.BoolVar(&watchStdin, "watch-stdin", false, "桌面宿主退出时自动收尾")
	flag.BoolVar(&printAddr, "print-addr", false, "向桌面宿主报告监听地址")
	flag.StringVar(&desktopHost, "desktop-host", "", "桌面宿主程序路径")
	flag.StringVar(&installer, "desktop-installer", "", "当前 Windows 安装包类型")
	flag.Parse()
	if err := validateSidecarLaunch(port, desktopHost, watchStdin, printAddr); err != nil {
		logrus.Fatal(err)
	}

	logrus.Infof("xiaohongshu-studio version: %s", version)
	proxy, err := configs.ResolveProxy(context.Background())
	if err != nil {
		logrus.Fatal(err)
	}
	configs.SetProxy(proxy)
	logrus.Infof("小红书网络配置: %s（%s）", proxy.Mode, proxy.Source)
	database, err := db.Open(defaultDBPath())
	if err != nil {
		logrus.Fatalf("无法初始化数据库: %v", err)
	}
	defer database.Close()
	settings, err := openSettingsStore(database)
	if err != nil {
		logrus.Fatalf("无法初始化模型配置存储: %v", err)
	}
	prompts, err := openPromptStore(database)
	if err != nil {
		logrus.Fatalf("无法初始化提示词存储: %v", err)
	}

	// 只用内置浏览器，缺失时直接退出，不拖到第一个请求才失败。
	binPath, err := browser.EnsureBrowser()
	if err != nil {
		logrus.Fatalf("%v", err)
	}
	logrus.Infof("using browser binary: %s", binPath)

	configs.InitHeadless(true)
	store, err := accounts.Open(defaultAccountsRoot(), database)
	if err != nil {
		logrus.Fatalf("无法初始化账号存储: %v", err)
	}
	manager := NewAccountManager(store)
	manager.PruneProfileCaches()
	if err := manager.migrateLegacyImages(); err != nil {
		_ = manager.Close()
		logrus.Fatalf("无法迁移旧图片: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go watchReaderEOF(os.Stdin, cancel)

	appServer := NewAccountAppServer(manager, os.Getenv("AUTH_TOKEN"))
	appServer.settings = settings
	appServer.prompts = prompts
	appServer.appUpdate = newDesktopUpdater(ctx, desktopHost, installer)
	if appServer.appUpdate != nil {
		defer appServer.appUpdate.close()
	}
	if err := appServer.StartContext(ctx, port, func(addr net.Addr) {
		fmt.Fprintf(os.Stdout, "XHS_STUDIO_ADDR=%s\n", addr.String())
	}); err != nil {
		logrus.Fatalf("failed to run server: %v", err)
	}
}

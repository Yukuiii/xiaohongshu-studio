# 红薯创作台桌面端（Tauri v2）

支持 **macOS Apple Silicon / ARM64** 与 **Windows x64**。桌面客户端是唯一产品入口，安装包包含 Go sidecar、`ui/dist/` 界面与 Chromium，运行时无需额外安装 Go、Node.js 或浏览器。

扫码登录会打开本机内置 Chromium 窗口。切到登录浏览器或最小化客户端时，正在打开或结束的登录操作会继续完成；后台暂停进度轮询，返回客户端后恢复。

桌面窗口、启动页和工作台参考 [Muse](https://muse.ai/) 的界面风格，并随系统切换深浅外观，标题栏、表单和浮层保持一致。下拉选项保留键盘选择与表单校验。任务、定时任务、提示词和设置页在主内容区居中。任务状态在两种主题下均以独立颜色区分。

发布结果提供「打开笔记」和「复制链接」；「打开笔记」使用系统默认浏览器，笔记访问仍遵循小红书登录和可见范围设置。

## 目录结构

- `package.json` / `package-lock.json`：统一管理 Tauri CLI、React、Vite 和测试依赖。
- `ui/`：桌面 WebView 界面、Vite 构建配置与 Vitest 回归测试；不提供独立网页开发服务器。
- `scripts/prepare.mjs`：每次构建最新界面，再准备 Go sidecar 与预置浏览器；下载使用 `browser/browser_checksums.txt` 固定 SHA-256 校验，也可复用本机缓存。
- `loading/index.html`：Tauri 启动加载及错误兜底页，不是业务界面产物。
- `src-tauri/`：Rust 宿主，管理单实例、托盘、sidecar、应用数据目录和更新退出信号。

React 界面由 Go 内嵌，宿主读取本次 sidecar 报告的监听地址后导航。优先监听 `127.0.0.1:18060`，冲突时回退随机回环端口。后端只接受宿主托管参数和回环监听，直接执行 Go 二进制不会启动独立服务。关窗隐藏到托盘，退出托盘时关闭 sidecar 标准输入，触发 Go 收尾。

## 环境要求

- Node.js 24+
- [go.mod](../go.mod) 指定的 Go 版本（当前为 1.27.4）
- Rust stable 与 Cargo
- macOS 需要 Xcode Command Line Tools
- Windows 需要 MSVC C++ 构建工具、Windows SDK 和 Microsoft Edge WebView2 Runtime

## 本地开发与打包

以下命令在仓库根目录执行，仅需安装一次桌面工程依赖：

```bash
npm --prefix desktop ci
```

启动桌面开发模式（启动前重建界面和 Go sidecar，并准备内置浏览器）：

```bash
npm --prefix desktop run dev
```

界面或 Go 源码修改后重新启动开发命令，以重新内嵌最新资源。这里不再启动单独的 Vite 页面或独立 Go 服务。

仅构建界面，适合执行 Go 测试前准备 embed 资源：

```bash
npm --prefix desktop run build:ui
```

运行界面回归测试：

```bash
npm --prefix desktop test
```

仅准备 sidecar 与浏览器资源：

```bash
npm --prefix desktop run prepare:assets
```

构建安装包，macOS 生成 `.app` / `.dmg`，Windows 生成 NSIS / MSI：

```bash
npm --prefix desktop run build
```

macOS shell 指定安装包版本（未设置时使用 `tauri.conf.json` 的默认值）：

```bash
VERSION=v1.2.3 npm --prefix desktop run build
```

Windows PowerShell 可先设置 `$env:VERSION = "v1.2.3"`，再运行构建命令。稳定版 tag 自动生成 `studio-update.json`，记录三个安装包的大小与 SHA-256，与安装包一起上传 Release。

## 应用更新

启动时和每 6 小时检查最新稳定版；「设置 → 应用更新」支持手动检查、下载、确认安装。下载校验成功且发布与定时任务已结束后，独立安装器等待应用退出再替换文件。

macOS 更新已安装 `.app`，Windows 沿用 NSIS 或 MSI 安装方式。账户、草稿、素材和任务记录继续使用原目录，不随安装包替换。旧版本可从 [GitHub Releases](https://github.com/Yukuiii/xiaohongshu-studio/releases) 下载对应安装包覆盖安装。

## 运行期数据目录

- **macOS**：`~/Library/Application Support/com.xiaohongshu.studio/`
- **Windows**：`%LOCALAPPDATA%\com.xiaohongshu.studio\`

主要内容：

- `accounts/`：独立浏览器 profile 与下载文件。
- `studio.db`：账号元数据、模型配置、提示词、草稿、发布保护、任务及计划。
- `uploads/`：上传与生成图片。
- `studio.log`：后端日志。
- `browser/current/`：仅 macOS，首次启动从内置 `chromium.tar.gz` 解压；Windows 使用安装目录的 `browser/`。

宿主通过 cwd 指定数据根，源码构建的桌面程序也使用同一系统应用数据目录。退出应用后备份完整目录，勿只备份数据库或图片引用；不要提交密钥、登录资料或运行数据。

## 高级环境配置

Go sidecar 继承启动桌面宿主时的环境，可通过 `XHS_PROXY` 显式配置小红书浏览器代理，通过 `XHS_BROWSER_DOWNLOAD_BASE` 调整构建时的浏览器下载源。构建阶段的下载变量不等于运行期代理设置；从图标启动的应用也不保证继承当前终端的环境。

`AUTH_TOKEN` 仍可为本机内部接口启用访问令牌，启用时在应用设置中填写相同令牌；它与模型 API Key 不同。内部 HTTP 接口用于 WebView 通信，不提供公网监听、远程桌面或单独部署方式。

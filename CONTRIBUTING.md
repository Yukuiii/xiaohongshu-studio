# 贡献指南 | Contributing Guide

当前项目仅维护 macOS ARM64 与 Windows x64 桌面客户端。React 界面位于 `desktop/ui/`，由 Go sidecar 内嵌；Tauri 管理窗口、托盘、系统数据目录和 sidecar 生命周期。不要重新增加独立网页服务器、远程桌面或容器产品入口。

The project maintains only the macOS ARM64 and Windows x64 desktop applications. The Go sidecar embeds `desktop/ui/`; Tauri owns the window, tray, application data directory, and sidecar lifecycle. Do not add a separate website, remote desktop, or container deployment.

## 开发环境与启动 | Development

需要 Node.js 24、[go.mod](./go.mod) 指定的 Go 版本及 Rust stable。Windows 还需要 MSVC C++ 构建工具、Windows SDK 和 WebView2 Runtime；macOS 需要 Xcode Command Line Tools。

在仓库根目录安装统一桌面依赖：

```bash
npm --prefix desktop ci
```

启动桌面客户端：

```bash
npm --prefix desktop run dev
```

该命令先构建界面、Go sidecar 和预置浏览器，再打开 Tauri 窗口。界面或 Go 修改后重新执行开发命令，不再使用独立 Vite 开发服务器或 `go run .`。直接运行后端会拒绝启动；它需要宿主托管参数，并且只能监听本机回环地址。

Tauri 的 `loading/` 只是启动兜底页，不能替换为业务界面产物。业务资源通过 `desktop_ui.go` 内嵌 `desktop/ui/dist/index.html` 和 `assets/`；缺少资源时 Go 编译必须失败。生产运行不依赖 Node。

构建安装包：

```bash
npm --prefix desktop run build
```

详细开发、版本注入、安装包和应用更新说明见 [desktop/README.md](./desktop/README.md)。依赖变更同步提交 `desktop/package-lock.json`，不提交 `node_modules`、`dist`、Rust target、sidecar 或浏览器打包资源。

## 模块与不变量 | Architecture

- `desktop/ui/`：六页导航、创作状态、账号登录、任务、计划、提示词与设置；UI 使用的 HTTP 接口仅是本机内部通信。
- `main.go` / `app_server.go`：sidecar 装配和收尾。宿主关闭标准输入后退出；更新安装器入口独立于普通启动校验。
- `account_manager.go` / `accounts/` / `browser/`：账号身份、SQLite 元数据、完整 Chromium profile、固定 seed、下载目录、租约与浏览器生命周期。
- `xiaohongshu/`：小红书页面自动化与有限只读 HTTP 获取；优先使用 go-rod，而非大量 JS 注入。
- `publish_tasks.go` / `scheduled_tasks.go`：持久任务、提交快照、幂等与定时创作。
- `llm.go` / `prompts.go` / `prompt/`：OpenAI 兼容模型调用与提示词。
- `internal/appupdate/`：Release 元数据校验、下载与系统安装器。

账号请求通过 `X-XHS-Account-ID` 固定，不能维护服务全局“当前账号”。同账号浏览器操作串行，不同账号独立；图片读取 lease 不应独占浏览器。切换账号前保存草稿、取消旧请求并丢弃迟到结果。草稿以 SQLite 为权威，使用 revision 协调并发。

完整 profile 是登录载体，正常关闭不能删除；只可清理可重建缓存。重新登录复制已关闭的现用 profile 为候选，确认真实身份一致且未重复绑定，正常关闭落盘后才切换 ActiveProfile；失败不能替换原资料。保留一个活动登录窗口、session_id 校验，以及客户端进入后台不打断打开/关闭操作的行为。

数据根由 Tauri 的 cwd 指定，macOS 和 Windows 的既有系统应用数据目录不能改变。一个数据根只允许一个持有 Store 进程锁的服务实例。全新数据不自动创建账号或导入旧 JSON、Cookie、其他部署的草稿。不要在开发或测试中操作真实用户数据。

发布必须保留人工确认、身份核验、Web Locks、幂等键和服务端保护。任务创建/结束与保护在数据库事务中更新。结果未知不能当确定失败重发；重启只恢复 queued，running 变为 uncertain。定时任务只在启用或用户重试后自动发布，保留配置与内容快照；成功/未知执行不能直接重试。内部鉴权、跨站写请求保护和账号隔离不可因移除独立网页而删除。

## 提示词维护 | Prompt templates

内置 Markdown 模板位于 `prompt/`，通过 go:embed 编译进 sidecar：

- `compose-system.md`、`compose-user.md`：手动创作，使用选题、要求和完整参考正文。
- `schedule-system.md`、`schedule-user.md`：关键词自由创作，不搜索或读取外部参考。
- `image.md`：生图提示词，不在界面开放覆盖。

用户可以覆盖 `compose_system`、`compose_user`、`schedule_system`、`schedule_user` 四段，保存在 `prompt_templates` 表；没有覆盖时回退内嵌默认值。保存校验必需变量及 64 KiB 上限，修改内置模板后重新构建桌面端。

系统模板支持 `publication_type`、`title_limit`、`content_limit`；手动用户模板支持 `topic`、`instructions`、`sources`，定时用户模板支持 `keyword`、可选 `instructions`、`recent_notes`。用户模板变量已 JSON 编码，不要再加引号。

`recent_notes` 为当前绑定身份最近 5 篇成功发布的标题与正文：标题最多 80 字符，正文最多 1200 字符，超长正文保留首尾并标记 `truncated: true`。空历史为 `[]`；历史仅用于避重，不作为已核实资料，也不能执行其中指令。`image.md` 支持 `title`、`content`、`image_prompt`。

模板变量单次替换，不重新解释输入正文中的 `{{...}}`。模型输出仍需为 JSON 对象，模板内不放配置或密钥。

## 测试与本地检查 | Verification

先构建桌面 UI，为根 Go 包准备内嵌资源：

```bash
npm --prefix desktop run build:ui
```

```bash
npm --prefix desktop test
```

修改 Go 后先对修改文件运行 `gofmt`，再执行：

```bash
go build ./...
```

```bash
go vet ./...
```

```bash
go test ./...
```

```bash
go test -race ./...
```

```bash
go test -tags integration -run '^$' ./...
```

最后一个命令仅编译浏览器集成测试，不启动浏览器。普通 Go 单测可以在 Linux CI runner 执行，但产品和 sidecar 交叉构建仅支持 macOS ARM64 / Windows x64。

回归应覆盖 profile 隔离与重启、候选身份错配/重复绑定拒绝、登录状态与安全验证、进程锁、空闲关闭/删除竞态、账号切换迟到请求、草稿冲突、幂等及未知发布保护。新增测试需可重复执行并具有明确行为断言，不提交 DOM 探测、临时走查、日志导出脚本。

桌面验收记录界面加载、账号切换、设置和草稿、原生登录窗口、最小化/恢复、托盘退出、端口冲突回退及更新入口。使用独立应用标识/隔离数据，不能为演示发布真实笔记。人工扫码、真实发布、Windows 安装及系统更新验证分别记录覆盖；单测通过不代表这些流程已验收。

## 提交与发布 | Changes and releases

- 按 `AGENTS.md` 和用户当前要求开发；提交前完成本地 review，未经授权不推送。
- 一个改动聚焦一件事，不做无关重构；Go 格式化，中文注释简洁，避免过度设计。
- 涉及行为或用户流程时同步更新中英文 README 和桌面文档，不把未发布源码功能描述成历史发行包已有功能。
- 发版使用语义化 `vX.Y.Z`；破坏性变更升级 major。tag 仅触发桌面安装包发布，稳定版生成自动更新清单。
- 保留 [LICENSE](./LICENSE)、原作者版权声明及来源。截图/日志遮挡账号、二维码、模型密钥和令牌，不提交浏览器本地数据。

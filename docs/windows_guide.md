# 红薯创作台 Windows 桌面安装指南

支持 Windows x64。本指南针对桌面客户端；界面、Go 后端和 Chromium 均随安装包提供，不需要另行启动网页或服务。

## 安装

1. 从 [GitHub Releases](https://github.com/Yukuiii/xiaohongshu-studio/releases) 下载 `-setup.exe` 或 `.msi`，二选一安装。
2. 确认已安装 Microsoft Edge WebView2 Runtime；Windows 11 通常已内置。
3. 从开始菜单启动红薯创作台。

关闭主窗口只会隐藏至托盘；需要停止全部后台任务时，从托盘选择退出。默认端口被占用时应用自动改用随机本机端口，无需手工打开浏览器或配置端口。

## 配置与创作

1. 在「设置」填写支持 OpenAI Responses API 的文字模型接口地址、API Key 和模型名称。地址包含服务商要求的版本路径，如 `https://api.openai.com/v1`。
2. 在「账号」添加账号并打开登录窗口。在本机 Chromium 中使用小红书 App 扫码，完成手机确认及安全验证。
3. 在「定时计划」创建计划，用一段提示词描述每次想写什么，选择账号、格式及时间。
4. 可选「试写一篇」预览，不创建发布任务。图文试写会通过单独配置的生图模型调用 Responses 的 `image_generation` 工具；长文不生图。
5. 核对下次执行时间后「保存并启用」，或先保存为暂停。工作台展示统计、历史记录和需要核对的结果。

登录会话最长保留 20 分钟，收起应用内提示不结束浏览器。重新登录必须与原账号绑定一致，扫码错号不会替换原资料。发布结果待确认时先到小红书核对，不要立即重复发布。

## 数据与升级

应用数据保存在 `%LOCALAPPDATA%\com.xiaohongshu.studio\`，包括 `accounts\`、`studio.db`、`uploads\` 和 `studio.log`。浏览器使用安装目录内的 `browser\`。本次桌面端收敛不改变已有桌面数据位置，也不自动导入其他部署的数据。

从托盘退出应用后，备份完整数据目录。该目录含模型密钥、登录资料和图片，需妥善保管。复制 profile 到不同机器不保证会话仍然有效。

在「设置 → 应用更新」检查并安装新版本；安装会沿用原来的 NSIS 或 MSI 方式和数据目录。不要在后台发布执行时强制结束程序。

## 从源码开发

需要 Node.js 24、[go.mod](../go.mod) 指定的 Go 版本、Rust stable（MSVC 工具链）、C++ Build Tools 与 Windows SDK。在仓库根目录依次执行：

```bash
npm --prefix desktop ci
```

```bash
npm --prefix desktop run dev
```

构建安装包：

```bash
npm --prefix desktop run build
```

详细构建与回归命令见[桌面开发说明](../desktop/README.md)与[贡献指南](../CONTRIBUTING.md)。

## 常见问题

- **应用无法启动：** 查看数据目录的 `studio.log`；确认 WebView2 Runtime 可用，并保留安装目录中的 sidecar 和 `browser\`。
- **被安全中心拦截：** 核对下载来源和保护历史中的具体文件，不要关闭整机防护或排除整个临时目录。
- **扫码后仍未登录：** 检查 Chromium 页面是否需要手机确认或额外安全验证。二维码过期时在该窗口内刷新。
- **定时任务没有执行：** 应用需要保持运行，可最小化或留在托盘；彻底退出后错过的时点不会补发。
- **代理未生效：** `XHS_PROXY` 需要进入桌面宿主的启动环境；代理客户端的分流规则也会影响出口，仅在另一终端设置变量不会改变已运行的应用。

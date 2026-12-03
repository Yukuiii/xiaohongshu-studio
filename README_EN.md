<img src="./desktop/ui/src/assets/logo.png" width="88" height="88" alt="Xiaohongshu Studio logo" />

# Xiaohongshu Studio · 红薯创作台

[中文](./README.md) · [Desktop development](./desktop/README.md) · [Windows guide](./docs/windows_guide.md) · [Contributing](./CONTRIBUTING.md)

A desktop application for creating Xiaohongshu posts, supporting **macOS Apple Silicon (ARM64)** and **Windows x64**. Give each content plan one prompt, an account and a schedule. The workspace shows upcoming publications and the outcomes of previous runs. The interface is in Chinese.

The current source maintains only the desktop application, not a standalone website or container deployment. Tauri hosts the React interface and manages a local Go sidecar. The sidecar listens only on loopback and cannot be launched as a standalone service. Historical releases retain their original delivery formats.

![Content plan and read-only sample preview, using local demonstration data](./docs/screenshots/schedule-trial.png)

## Install and update

Download an installer from [GitHub Releases](https://github.com/Yukuiii/xiaohongshu-studio/releases):

- **macOS Apple Silicon**: Open the `.dmg` and drag the application into Applications. Builds are currently unsigned; verify the download source before allowing the application through system prompts.
- **Windows x64**: Choose either `-setup.exe` or `.msi`. Microsoft Edge WebView2 Runtime is required and is usually present on Windows 11.

Installers include the Go backend and Chromium; users do not need Go, Node.js, or a separate browser. Closing the main window keeps the application running in the tray. Use the tray's quit action to stop it completely.

The application checks for stable updates at startup and every six hours. Settings → Application update also supports manual checking, downloading, and installation. Downloads are checked against the release size and SHA-256. Installation waits for publication and scheduled work to finish and preserves the existing application data directory.

## Create your first plan

1. Configure a text model supporting the OpenAI **Responses API** in Settings. Samples and scheduled writing both call `POST /responses` with `stream: true`. Only a completed event stream is used; interrupted drafts are not published and there is no fallback to Chat Completions. Enter the provider's base URL (including `/v1` if required) or the full Responses endpoint. Covers use the separately configured image model, URL and API key, also via streaming `POST /responses`. Its channel must support the `image_generation` tool; it can be the same tool-capable Codex channel as the text model. There is no fallback to `/images/generations`.
2. To try a sample you do not need to add or select an account. Without one, the sample uses no account history. Select an account to save a plan; sign in and bind its identity before enabling automatic publication.
3. Choose **Create plan** from the workspace. Describe what to write each time in a single prompt, including any audience, tone, and style preferences. No separate keywords or template variables are needed. The name is optional.
4. Select the account, format, and schedule. New plans use the computer’s current time zone; editing a plan keeps its saved zone. For image posts, choose 1–9 images (default: 1). **Try a sample** generates that many images to browse in the phone preview; more images typically take longer and cost more. Long-form samples preview text only. Trying a sample never saves a plan, enqueues a task, or publishes anything.
5. Check the next execution time and save as paused or **save and enable**. Each scheduled execution generates a fresh note, not the sample shown in the preview.

The workspace shows successful publications over the past seven days, active and upcoming plans, outcomes requiring verification, and paginated publication history. These are local execution statistics, not views or likes. Both samples and history use the same read-only phone preview. There is no manual editor or publish-now action.

## Accounts and sign-in

Each account persists a complete Chromium profile, including Cookies, localStorage, IndexedDB, Service Workers, and settings, with a fixed seed and a separate download directory. Browsers start on demand, are reused, and close after ten idle minutes while retaining data. Browser work is serialized per account; different accounts operate independently.

Account lists display cached checks. Background checks run at startup and every ten minutes, skip busy accounts and active sign-ins, and do not interpret network errors as sign-out. Refresh status checks immediately. Publication still verifies the real identity.

Sign-in uses a local browser window only. Opening or ending that window continues while the application is minimized or loses focus; progress polling resumes in the foreground. Dismissing the in-app prompt does not end the browser session. Use End sign-in window to end it explicitly; incomplete sessions expire after twenty minutes.

Signing in again uses a candidate profile and activates it only after checking the bound identity and saving the browser data. Cancellation, failure, or scanning with the wrong account preserves the previous profile.

## Network proxy

At startup, the desktop app reads the current user's manual macOS or Windows proxy settings. The Xiaohongshu browser, identity checks, background checks share the same proxy and bypass rules. `XHS_PROXY` explicitly overrides the system settings. A failed proxy does not trigger a direct fallback. PAC, auto-discovery, and proxies requiring credentials are not supported; see [advanced network configuration](./desktop/README.md#高级环境配置).

After changing system settings, quit completely from the tray and reopen the application; closing its window does not reload the proxy. The proxy client can still route Xiaohongshu through DIRECT, so using a proxy does not guarantee a particular node's exit IP.

## Publication and schedules

Each account accepts one unfinished publication task. Accepted tasks use the submitted snapshot, unaffected by subsequent plan edits. Queued tasks resume after restart. Interrupted running tasks become uncertain and are never automatically resubmitted.

**Check Xiaohongshu before clearing an uncertain publication's protection.** Missing note links do not turn confirmed publication into failure or trigger another publication.

Scheduled writing uses the plan’s own prompt and the bound identity's five most recent successful titles and bodies to avoid repetition. It does not search external reference posts, and history is not treated as verified factual evidence. Image posts generate the selected number of pictures in order and are submitted only when all are ready; native long-form posts lay out the full text into cards without an image model. Long-form text allows 10,000 characters; titles retain the 20-character limit.

Enabling a schedule authorizes automatic publication without reviewing each run. **Keep the application running**, either minimized or in the tray. Quitting stops execution; missed times are not replayed. Busy occurrences are recorded as skipped. Only the latest failed or skipped execution may be retried, never a successful or uncertain publication.

Upgrading combines the previous keyword and non-empty instructions into one prompt per plan. Schedule times, account bindings, enabled states, and history are retained. Archived manual drafts and global templates are not deleted or used for new content; move any custom global writing style into the desired plans and try a sample. Back up the application data before upgrading.

## Storage and backups

Existing desktop data locations are unchanged:

- **macOS**: `~/Library/Application Support/com.xiaohongshu.studio/`
- **Windows**: `%LOCALAPPDATA%\com.xiaohongshu.studio\`

| Data | Location |
| --- | --- |
| Account browser profiles and downloads | `accounts/` |
| Account metadata, models, prompts, drafts, publication protection, tasks, and schedules | `studio.db` (SQLite) |
| Uploaded and generated images | `uploads/`, separated by account |
| Backend log | `studio.log` |

Quit from the tray before backing up the entire directory. It contains model keys and sign-in credentials and must be kept private. Include `uploads/`; draft image references are not substitutes for the files. Restoring profiles on a different computer or operating system may invalidate sessions.

Reset browser data preserves the account identity, seed, drafts, and images. Removing an account deletes its data and images while retaining task history. Accounts with unfinished publications cannot be reset or removed. A fresh data directory does not import legacy JSON, Cookie files, or data from other deployment formats.

## Development

See [Desktop development](./desktop/README.md) and [Contributing](./CONTRIBUTING.md). Building requires Node.js 24, the Go version specified in [go.mod](./go.mod), and stable Rust. Build the interface, Go sidecar, and installers through the desktop package rather than launching a separate website or Go service.

## Origin and license

This project builds on the browser automation and HTTP functionality of [xpzouying/xiaohongshu-mcp](https://github.com/xpzouying/xiaohongshu-mcp). Original attribution is **Copyright 2025 xpzouying**. The project uses the [Apache License 2.0](./LICENSE) and retains the original attribution and license notices.

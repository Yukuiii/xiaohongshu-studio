<img src="./desktop/ui/src/assets/logo.png" width="88" height="88" alt="Xiaohongshu Studio logo" />

# Xiaohongshu Studio · 红薯创作台

[中文](./README.md) · [Desktop development](./desktop/README.md) · [Windows guide](./docs/windows_guide.md) · [Contributing](./CONTRIBUTING.md)

A desktop application for creating Xiaohongshu posts, supporting **macOS Apple Silicon (ARM64)** and **Windows x64**. Research topics, select references, draft with AI, add images, and confirm publication in one application. Each account has separate sign-in data, browser storage, and drafts. The interface is in Chinese.

The current source maintains only the desktop application, not a standalone website or container deployment. Tauri hosts the React interface and manages a local Go sidecar. The sidecar listens only on loopback and cannot be launched as a standalone service. Historical releases retain their original delivery formats.

![Xiaohongshu Studio workspace](./docs/screenshots/react-workspace.png)

## Install and update

Download an installer from [GitHub Releases](https://github.com/Yukuiii/xiaohongshu-studio/releases):

- **macOS Apple Silicon**: Open the `.dmg` and drag the application into Applications. Builds are currently unsigned; verify the download source before allowing the application through system prompts.
- **Windows x64**: Choose either `-setup.exe` or `.msi`. Microsoft Edge WebView2 Runtime is required and is usually present on Windows 11.

Installers include the Go backend and Chromium; users do not need Go, Node.js, or a separate browser. Closing the main window keeps the application running in the tray. Use the tray's quit action to stop it completely.

The application checks for stable updates at startup and every six hours. Settings → Application update also supports manual checking, downloading, and installation. Downloads are checked against the release size and SHA-256. Installation waits for publication and scheduled work to finish and preserves the existing application data directory.

## Features

- Search posts, read complete bodies, and select 1–5 references.
- Generate and edit titles, text, tags, and image descriptions using your own OpenAI-compatible model, or write manually.
- Customize manual and scheduled writing prompts; the image prompt remains built in.
- Upload local pictures or generate images with a separately configured model.
- Manage multiple accounts with isolated, persistent Chromium profiles.
- Review and confirm publication, then track the background task without freezing the editor.
- View publication history across accounts and open or copy published note links.
- Schedule keyword-driven creation using daily, weekly, monthly, or Cron rules, with one generated image or native long-form text cards.

## First use

1. Open Settings and enter the text model's URL, API key, and model name. Include the provider's version path, such as `https://api.openai.com/v1`; `/v1` is not appended automatically.
2. Add an account and open its sign-in window. Scan the QR code in the local Chromium window and complete phone confirmation and security checks.
3. Enter a topic and keywords in Workspace, search, and choose references.
4. Add writing instructions, generate a draft, and edit the title, body, and tags; manual writing is also supported.
5. Upload pictures or generate images, then check the cover and ordering. Generation requires an `images/generations` endpoint; uploading does not require an image model.
6. Review the selected account, content, and visibility, explicitly confirm publication, then track its result under Tasks.

Selected reference bodies are sent to the configured text model. Saved API keys are not returned to the interface; leaving the key empty retains it for the same provider URL. A changed URL requires a new key.

Image posts allow a title of 20 counted characters (English letters and digits count as half), a body and tags of up to 1,000 characters, and 1–9 JPEG, PNG, WebP, or GIF images of up to 10 MiB each.

The interface takes visual cues from [Muse](https://muse.ai/), follows the system's light/dark appearance, and centers task, schedule, prompt, and settings pages. Select menus support keyboard interaction.

## Accounts and sign-in

Each account persists a complete Chromium profile, including Cookies, localStorage, IndexedDB, Service Workers, and settings, with a fixed seed and a separate download directory. Browsers start on demand, are reused, and close after ten idle minutes while retaining data. Browser work is serialized per account; different accounts operate independently.

Account lists display cached checks. Background checks run at startup and every ten minutes, skip busy accounts and active sign-ins, and do not interpret network errors as sign-out. Refresh status checks immediately. Search and publication still verify the real identity.

Sign-in uses a local browser window only. Opening or ending that window continues while the application is minimized or loses focus; progress polling resumes in the foreground. Dismissing the in-app prompt does not end the browser session. Use End sign-in window to end it explicitly; incomplete sessions expire after twenty minutes.

Signing in again uses a candidate profile and activates it only after checking the bound identity and saving the browser data. Cancellation, failure, or scanning with the wrong account preserves the previous profile.

## Network proxy

At startup, the desktop app reads the current user's manual macOS or Windows proxy settings. The Xiaohongshu browser, identity checks, background checks, and reference-body requests share the same proxy and bypass rules. `XHS_PROXY` explicitly overrides the system settings. A failed proxy does not trigger a direct fallback. PAC, auto-discovery, and proxies requiring credentials are not supported; see [advanced network configuration](./desktop/README.md#高级环境配置).

After changing system settings, quit completely from the tray and reopen the application; closing its window does not reload the proxy. The proxy client can still route Xiaohongshu through DIRECT, so using a proxy does not guarantee a particular node's exit IP.

## Publication and schedules

Each account accepts one unfinished publication task. Accepted tasks use the submitted snapshot, unaffected by subsequent draft edits. Queued tasks resume after restart. Interrupted running tasks become uncertain and are never automatically resubmitted.

**Check Xiaohongshu before clearing an uncertain publication's protection.** Missing note links do not turn confirmed publication into failure or trigger another publication.

Scheduled writing uses the keyword, optional instructions, and the bound identity's five most recent successful titles and bodies to avoid repetition. It does not search external reference posts, and history is not treated as verified factual evidence. Image posts generate one picture; native long-form posts lay out the full text into cards without an image model. Long-form text allows 10,000 characters; titles retain the 20-character limit.

Enabling a schedule authorizes automatic publication without reviewing each run. **Keep the application running**, either minimized or in the tray. Quitting stops execution; missed times are not replayed. Busy occurrences are recorded as skipped. Only the latest failed or skipped execution may be retried, never a successful or uncertain publication.

Built-in prompts are embedded from [`prompt/`](./prompt/). Overrides are stored in local SQLite and apply to the next composition. Keep the listed `{{variables}}`; Reset restores the built-in template. Changing source templates requires rebuilding the application.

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

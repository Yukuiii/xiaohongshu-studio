import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import App from "./App.jsx";

const A = {
  id: "A",
  name: "账号A",
  nickname: "作者A",
  user_id: "user-A",
  browser_status: "stopped",
  busy: false,
  is_logged_in: true,
  login_checked_at: "2026-11-13T08:00:00Z",
};
const expiredA = { ...A, is_logged_in: false };
const challengedA = { ...A, verification_required: true };
const verification = {
  account_id: "A",
  status: "verification_required",
  verification_required: true,
  is_logged_in: false,
  error_code: "XHS_VERIFICATION_REQUIRED",
  message: "小红书要求验证身份，请使用绑定账号的手机完成安全验证。",
};
const B = {
  id: "B",
  name: "账号B",
  browser_status: "stopped",
  busy: false,
  is_logged_in: false,
  login_checked_at: null,
};
const ok = (data) => ({
  ok: true,
  status: 200,
  json: async () => ({ success: true, data }),
});

function service(accounts = [A, B]) {
  let settings = {
    initialized: true,
    text: { base_url: "", model: "", has_api_key: false },
    image: { base_url: "", model: "", has_api_key: false },
  };
  const fetch = vi.fn(async (url, options) => {
    if (url.startsWith("/api/v1/overview?"))
      return ok({ page_size: 20, overview: { plans: 0, total: 0, needs_review: [], upcoming: [], records: [] } });
    if (url === "/api/v1/schedules") return ok({ schedules: [] });
    if (url === "/api/v1/settings") {
      if (options.method === "PUT") {
        const body = JSON.parse(options.body);
        settings = {
          initialized: true,
          ...Object.fromEntries(
            ["text", "image"].map((kind) => [
              kind,
              {
                base_url: body[kind].base_url,
                model: body[kind].model,
                has_api_key:
                  body[kind].api_key === undefined
                    ? settings[kind].has_api_key
                    : Boolean(body[kind].api_key),
              },
            ]),
          ),
        };
      }
      return ok(settings);
    }
    if (url === "/api/v1/accounts" && options.method === "POST")
      return ok({ account: { id: "C", name: "新账号" } });
    if (url.endsWith("/reset-profile")) {
      const id = url.split("/").at(-2);
      accounts = accounts.map((item) =>
        item.id === id
          ? {
              ...item,
              is_logged_in: false,
              login_checked_at: A.login_checked_at,
            }
          : item,
      );
      return ok({ account: accounts.find((item) => item.id === id) });
    }
    if (url === "/api/v1/accounts")
      return ok({ accounts, legacy_account_id: "A" });
    if (url.endsWith("/login/browser"))
      return ok({
        account_id: options.headers["X-XHS-Account-ID"],
        session_id: "session-C",
        mode: "native",
        status: "waiting_scan",
        is_logged_in: false,
      });
    if (url.endsWith("/login/session")) {
      return ok({
        account_id: options.headers["X-XHS-Account-ID"],
        is_logged_in: false,
        status: "waiting_scan",
      });
    }
    if (url.endsWith("/account/verify")) {
      const id = options.headers["X-XHS-Account-ID"];
      accounts = accounts.map((item) =>
        item.id === id
          ? {
              ...item,
              is_logged_in: false,
              login_checked_at: A.login_checked_at,
            }
          : item,
      );
      return ok({
        account_id: id,
        is_logged_in: false,
        status: "not_logged_in",
      });
    }
    return ok({});
  });
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

function accountsPage() {
  history.replaceState(null, "", "/#accounts");
}

async function navigatePage(page) {
  await act(async () => {
    history.replaceState(null, "", `/#${page}`);
    window.dispatchEvent(new HashChangeEvent("hashchange"));
  });
}

const deferred = () => {
  let resolve;
  const promise = new Promise((done) => {
    resolve = done;
  });
  return { promise, resolve };
};
const listCalls = (fetch) =>
  fetch.mock.calls.filter(([url]) => url === "/api/v1/accounts");

describe("桌面导航", () => {
  it.each(["", "tasks", "prompts"])("入口 #%s 回到总览，只挂载四个导航入口", async (hash) => {
    history.replaceState(null, "", `/#${hash}`);
    const fetch = service([]);
    render(<App />);
    await screen.findByRole("heading", { name: "创建第一个内容计划" });
    expect(location.hash).toBe("#workspace");
    const nav = within(screen.getByRole("navigation", { name: "页面导航" }));
    expect(nav.getAllByRole("button").map((button) => button.textContent)).toEqual([
      "工作台", "定时计划", "账号", "设置",
    ]);
    expect(nav.getByRole("button", { name: "工作台" })).toHaveAttribute("aria-current", "page");
    expect(fetch.mock.calls.map(([url]) => url).sort()).toEqual([
      "/api/v1/accounts", "/api/v1/overview?page=1", "/api/v1/settings",
    ]);
  });

  it("计划页按服务端已保存的模型显示引导，不把未保存的设置算作已配置", async () => {
    service([]);
    render(<App />);
    await navigatePage("settings");
    for (const name of [/文字模型/, /生图模型/]) {
      const group = within(screen.getByRole("group", { name }));
      for (const [label, value] of [["接口地址", "https://example.test/v1"], ["API Key", "fixture-key"], ["模型名称", "fixture"]])
        fireEvent.change(group.getByLabelText(label), { target: { value } });
    }
    await navigatePage("schedules");
    const setup = await screen.findByRole("link", { name: "设置", exact: true });
    expect(setup.parentElement).toHaveTextContent("请先到设置中配置文字模型和生图模型。");
    expect(screen.queryByRole("link", { name: "添加账号" })).not.toBeInTheDocument();
    await navigatePage("settings");
    fireEvent.submit(document.querySelector("#settings-form"));
    await screen.findByText("模型配置已保存到服务端，重启应用后可继续使用。");
    await navigatePage("schedules");
    expect(await screen.findByRole("link", { name: "添加账号" })).toHaveAttribute("href", "#accounts");
    expect(screen.queryByRole("link", { name: "设置", exact: true })).not.toBeInTheDocument();
  });

  it("切页不中断试写，后台完成后返回仍能翻看原配图", async () => {
    const fetch = service([]);
    const original = fetch.getMockImplementation();
    const trial = deferred();
    const model = { base_url: "https://example.test/v1", model: "fixture", has_api_key: true };
    fetch.mockImplementation((url, options) => {
      if (url === "/api/v1/settings") return ok({ initialized: true, text: model, image: model });
      if (url === "/api/v1/schedules/preview") return trial.promise;
      return original(url, options);
    });
    render(<App />);
    await navigatePage("schedules");
    fireEvent.click(await screen.findByRole("button", { name: "新增定时计划" }));
    fireEvent.change(screen.getByLabelText("创作提示词"), { target: { value: "早餐图文" } });
    fireEvent.click(screen.getByLabelText("配图张数"));
    fireEvent.click(screen.getByRole("option", { name: "2 张" }));
    fireEvent.click(screen.getByRole("button", { name: "试写一篇" }));
    const requests = () => fetch.mock.calls.filter(([url]) => url === "/api/v1/schedules/preview");
    const editor = screen.getByRole("dialog", { name: "新增定时计划" });
    await navigatePage("workspace");
    expect(editor).not.toHaveAttribute("open");
    expect(requests()[0][1].signal.aborted).toBe(false);
    expect(await screen.findByText("正在试写…")).toBeVisible();
    await act(async () => trial.resolve(ok({ title: "早餐示例", content: "正文", image_data_urls: ["data:image/png;base64,AA==", "data:image/png;base64,AQ=="] })));
    await navigatePage("schedules");
    expect(within(screen.getByRole("dialog", { name: "新增定时计划" })).getByRole("heading", { name: "早餐示例" })).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "预览下一张配图" }));
    await navigatePage("settings");
    await navigatePage("schedules");
    expect(screen.getByRole("img", { name: "试写配图 2" })).toBeVisible();
    expect(requests()).toHaveLength(1);
  });

  it("每次从总览创建计划都打开新编辑器，直接导航不会打开", async () => {
    service([A]);
    render(<App />);
    await navigatePage("schedules");
    expect(screen.queryByRole("heading", { name: "新增定时计划" })).not.toBeInTheDocument();
    for (let i = 0; i < 2; i++) {
      await navigatePage("workspace");
      fireEvent.click(await screen.findByRole("button", { name: "创建第一个计划" }));
      expect(await screen.findByRole("heading", { name: "新增定时计划" })).toBeVisible();
      expect(location.hash).toBe("#schedules");
      fireEvent.click(screen.getByRole("button", { name: "取消编辑" }));
      expect(screen.queryByRole("heading", { name: "新增定时计划" })).not.toBeInTheDocument();
    }
  });

  it("设置页保留应用更新，离开页面取消未完成的更新检查", async () => {
    const fetch = service();
    const original = fetch.getMockImplementation();
    const checking = deferred();
    fetch.mockImplementation((url, options) => {
      if (url === "/api/v1/app-update") return Promise.resolve(ok({ current_version: "1.2.0", phase: "current" }));
      if (url === "/api/v1/app-update/check") return checking.promise;
      return original(url, options);
    });
    render(<App />);
    await navigatePage("settings");
    expect(await screen.findByText("当前版本 1.2.0")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "检查更新" }));
    const [, request] = fetch.mock.calls.find(([url]) => url === "/api/v1/app-update/check");
    expect(request.method).toBe("POST");
    await navigatePage("workspace");
    expect(request.signal.aborted).toBe(true);
    await act(async () => checking.resolve(ok({ current_version: "1.2.0", phase: "available" })));
    expect(screen.queryByRole("button", { name: "下载更新" })).not.toBeInTheDocument();
  });

  it("启动、换页、切换账号和后台恢复不调用手动创作或保护轮询", async () => {
    vi.useFakeTimers();
    localStorage.setItem("hongshu-workbench.account.v1", "A");
    const fetch = service();
    const { unmount } = render(<App />);
    await act(async () => {});
    await navigatePage("accounts");
    const row = screen.getByRole("region", { name: "账号 账号B" });
    fireEvent.click(within(row).getByRole("button", { name: "切换账号" }));
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号B");
    await navigatePage("settings");
    await navigatePage("schedules");
    await navigatePage("tasks");
    await act(async () => {
      window.dispatchEvent(new Event("pagehide"));
      window.dispatchEvent(new Event("pageshow"));
      await vi.advanceTimersByTimeAsync(65000);
    });
    unmount();
    const allowed = ["/accounts", "/settings", "/app-update", "/schedules", "/overview"];
    expect(fetch.mock.calls.filter(([url, { method }]) =>
      method !== "GET" || !allowed.includes(url.replace("/api/v1", "").split("?")[0]),
    )).toEqual([]);
  });
});

describe("账号选择界面", () => {
  it("已登录账号隐藏登录入口，加载和切换均不打开登录窗口", async () => {
    accountsPage();
    const fetch = service([A, B]);
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    expect(within(row).getByText(/已登录/)).toBeVisible();
    expect(
      within(row).queryByRole("button", { name: /^(重新登录|登录|继续登录)$/ }),
    ).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "切换账号" }));
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    expect(
      fetch.mock.calls.some(([path]) => path.endsWith("/login/browser")),
    ).toBe(false);
  });

  it("巡检安全验证优先于登录缓存，完成验证后移除警告和入口", async () => {
    vi.useFakeTimers();
    accountsPage();
    let cached = A;
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((path, options) => {
      if (path === "/api/v1/accounts")
        return Promise.resolve(ok({ accounts: [cached], legacy_account_id: "A" }));
      if (path.endsWith("/login/session")) {
        cached = A;
        return Promise.resolve(ok({ account_id: "A", status: "logged_in", is_logged_in: true }));
      }
      return original(path, options);
    });
    render(<App />);
    await act(async () => {});
    const row = screen.getByRole("region", { name: "账号 账号A" });
    cached = challengedA;
    await act(async () => vi.advanceTimersByTime(60000));
    expect(within(row).getByText(/需要安全验证/)).toBeVisible();
    expect(within(row).getByRole("status")).toHaveTextContent("请点击「安全验证」");
    expect(within(row).queryByText(/^已登录/)).not.toBeInTheDocument();
    expect(row.querySelector(".accounts-avatar")).not.toHaveClass("connected");
    expect(screen.getByLabelText("当前账号").querySelector(".status-dot")).not.toHaveClass("connected");
    expect(document.querySelector('[data-page="accounts"] .status-dot')).not.toHaveClass("connected");
    expect(fetch.mock.calls.some(([path]) => path.endsWith("/account/verify"))).toBe(false);
    await act(async () => {
      fireEvent.click(within(row).getByRole("button", { name: "安全验证" }));
    });
    expect(screen.getByRole("dialog", { name: "扫码登录 · 账号A" })).toBeVisible();
    await act(async () => vi.advanceTimersByTime(2000));
    expect(within(row).getByText(/^已登录/)).toBeVisible();
    expect(within(row).queryByRole("status")).not.toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: "安全验证" })).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "扫码登录 · 账号A" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("当前账号").querySelector(".status-dot")).toHaveClass("connected");
  });

  it.each([false, true])("手动检查保留具体验证提示，无会话时只提供安全验证入口（错误响应：%s）", async (asError) => {
    accountsPage();
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    const refresh = deferred();
    let checked = false;
    fetch.mockImplementation((path, options) => {
      if (path === "/api/v1/accounts" && checked) return refresh.promise;
      if (path.endsWith("/account/verify")) {
        checked = true;
        return Promise.resolve(asError
          ? { ok: false, status: 409, json: async () => ({ success: false, code: verification.error_code, error: verification.message }) }
          : ok(verification));
      }
      return original(path, options);
    });
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    fireEvent.click(within(row).getByRole("button", { name: "刷新状态" }));
    await within(row).findByRole("button", { name: "安全验证" });
    expect(within(row).getByRole("status")).toHaveTextContent(verification.message);
    expect(screen.queryByText("暂时无法检查登录状态，请稍后重试。")).not.toBeInTheDocument();
    expect(within(row).queryByRole("button", { name: /继续登录|结束登录窗口/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("dialog", { name: "扫码登录 · 账号A" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("当前账号").querySelector(".status-dot")).not.toHaveClass("connected");
    await act(async () => refresh.resolve(ok({ accounts: [challengedA], legacy_account_id: "A" })));
    expect(within(row).getByRole("status")).toHaveTextContent(verification.message);
  });

  it("账号卡片优先显示头像，缺少头像时使用昵称首字", async () => {
    accountsPage();
    const avatar = "https://sns-avatar-qc.xhscdn.com/avatar/example.webp";
    service([{ ...A, avatar }, B]);
    render(<App />);
    const rowA = await screen.findByRole("region", { name: "账号 账号A" });
    const image = rowA.querySelector(".accounts-avatar img");
    expect(image).toHaveAttribute("src", avatar);
    expect(image).toHaveAttribute("referrerpolicy", "no-referrer");
    fireEvent.error(image);
    expect(rowA.querySelector(".accounts-avatar img")).toBeNull();
    expect(rowA.querySelector(".accounts-avatar")).toHaveTextContent("作");
    const rowB = screen.getByRole("region", { name: "账号 账号B" });
    expect(rowB.querySelector(".accounts-avatar img")).toBeNull();
    expect(rowB.querySelector(".accounts-avatar")).toHaveTextContent("账");
  });

  it("绑定账号状态未知时先检查，确认失效后才提供重新登录", async () => {
    accountsPage();
    const fetch = service([{ ...expiredA, login_checked_at: null }]);
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    expect(within(row).getByText(/登录状态待检查/)).toBeVisible();
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "刷新状态" }));
    fireEvent.click(
      await within(row).findByRole("button", { name: "重新登录" }),
    );
    await screen.findByRole("dialog", { name: "扫码登录 · 账号A" });
    expect(
      fetch.mock.calls.filter(([path]) => path.endsWith("/account/verify")),
    ).toHaveLength(1);
    expect(
      fetch.mock.calls.filter(
        ([path, options]) =>
          path.endsWith("/login/browser") && options.method === "POST",
      ),
    ).toHaveLength(1);
  });

  it.each([true, false])(
    "检查异常不把已登录或未知账号当成失效（已登录：%s）",
    async (loggedIn) => {
      accountsPage();
      const fetch = service([
        loggedIn ? A : { ...expiredA, login_checked_at: null },
      ]);
      const original = fetch.getMockImplementation();
      fetch.mockImplementation((path, options) =>
        path.endsWith("/account/verify")
          ? Promise.resolve({
              ok: false,
              status: 503,
              json: async () => ({ success: false, error: "检查暂时失败" }),
            })
          : original(path, options),
      );
      render(<App />);
      const row = await screen.findByRole("region", { name: "账号 账号A" });
      fireEvent.click(within(row).getByRole("button", { name: "刷新状态" }));
      await screen.findByText("暂时无法检查登录状态，请稍后重试。");
      expect(
        within(row).queryByRole("button", { name: "重新登录" }),
      ).not.toBeInTheDocument();
      expect(
        fetch.mock.calls.some(([path]) => path.endsWith("/login/browser")),
      ).toBe(false);
    },
  );

  it("未绑定的新账号保留首次登录入口", async () => {
    accountsPage();
    const fetch = service([B]);
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号B" });
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    fireEvent.click(
      within(row).getByRole("button", { name: "登录", exact: true }),
    );
    await screen.findByRole("dialog", { name: "扫码登录 · 账号B" });
    const request = fetch.mock.calls.find(
      ([path, options]) =>
        path.endsWith("/login/browser") && options.method === "POST",
    );
    expect(request[1].headers["X-XHS-Account-ID"]).toBe("B");
  });

  it("已有登录窗口只显示继续登录，恢复原会话", async () => {
    accountsPage();
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((path, options) =>
      path === "/api/v1/accounts"
        ? Promise.resolve(
            ok({
              accounts: [A],
              legacy_account_id: "A",
              active_login: { account_id: "A", session_id: "session-C" },
            }),
          )
        : original(path, options),
    );
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    fireEvent.click(within(row).getByRole("button", { name: "继续登录" }));
    const dialog = await screen.findByRole("dialog", {
      name: "扫码登录 · 账号A",
    });
    expect(
      await within(dialog).findByText(/登录浏览器已在本机弹出/),
    ).toBeVisible();
    expect(
      fetch.mock.calls.filter(
        ([path, options]) =>
          path === "/api/v1/login/browser" && options.method === "POST",
      ),
    ).toHaveLength(1);
  });

  it("巡检缓存确认失效才出现重新登录，恢复登录后自动隐藏", async () => {
    vi.useFakeTimers();
    accountsPage();
    let cached = A;
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((path, options) =>
      path === "/api/v1/accounts"
        ? Promise.resolve(ok({ accounts: [cached], legacy_account_id: "A" }))
        : original(path, options),
    );
    render(<App />);
    await act(async () => {});
    const row = screen.getByRole("region", { name: "账号 账号A" });
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    cached = expiredA;
    await act(async () => {
      vi.advanceTimersByTime(60000);
    });
    expect(within(row).getByRole("button", { name: "重新登录" })).toBeVisible();
    cached = A;
    await act(async () => {
      vi.advanceTimersByTime(60000);
    });
    expect(
      within(row).queryByRole("button", { name: "重新登录" }),
    ).not.toBeInTheDocument();
    expect(
      fetch.mock.calls.filter(
        ([path]) =>
          path.endsWith("/account/verify") || path.endsWith("/login/browser"),
      ),
    ).toHaveLength(0);
  });

  it("普通加载、页面切换、恢复可见和账号切换仅展示缓存，不自动检查登录", async () => {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    localStorage.setItem("hongshu-workbench.account.v1", "A");
    const fetch = service();
    render(<App />);
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A"),
    );
    expect(
      document.querySelector('[data-page="accounts"] .status-dot'),
    ).toHaveClass("connected");
    await navigatePage("accounts");
    const rowA = screen.getByRole("region", { name: "账号 账号A" });
    const rowB = screen.getByRole("region", { name: "账号 账号B" });
    expect(within(rowA).getByText(/已登录 · 浏览器已停止/)).toBeVisible();
    expect(within(rowB).getByText(/未登录 · 浏览器已停止/)).toBeVisible();
    expect(listCalls(fetch)).toHaveLength(2);
    fireEvent.click(within(rowB).getByRole("button", { name: "切换账号" }));
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号B");
    await act(async () => {
      hidden.mockReturnValue(true);
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await act(async () => {
      hidden.mockReturnValue(false);
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(listCalls(fetch)).toHaveLength(3);
    await navigatePage("workspace");
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/account/verify")),
    ).toHaveLength(0);
    hidden.mockRestore();
  });

  it("账号页可见时每60秒静默刷新，保留卡片和当前账号", async () => {
    vi.useFakeTimers();
    accountsPage();
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    const late = deferred();
    let pending = false;
    fetch.mockImplementation((url, options) =>
      url === "/api/v1/accounts" && pending
        ? late.promise
        : original(url, options),
    );
    render(<App />);
    await act(async () => {});
    await navigatePage("workspace");
    await navigatePage("accounts");
    expect(listCalls(fetch)).toHaveLength(2);
    pending = true;
    await act(async () => vi.advanceTimersByTime(59999));
    expect(listCalls(fetch)).toHaveLength(2);
    await act(async () => vi.advanceTimersByTime(1));
    expect(listCalls(fetch)).toHaveLength(3);
    expect(screen.getByRole("region", { name: "账号 账号A" })).toBeVisible();
    await act(async () =>
      late.resolve(ok({ accounts: [A], legacy_account_id: "A" })),
    );
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A");
    await navigatePage("workspace");
    await act(async () => vi.advanceTimersByTime(120000));
    expect(listCalls(fetch)).toHaveLength(3);
  });

  it("隐藏和卸载取消列表读取，恢复可见后旧响应不能覆盖新缓存", async () => {
    vi.useFakeTimers();
    accountsPage();
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    const old = deferred();
    let pending = false;
    fetch.mockImplementation((url, options) =>
      url === "/api/v1/accounts" && pending
        ? old.promise
        : original(url, options),
    );
    const { unmount } = render(<App />);
    await act(async () => {});
    pending = true;
    await act(async () => vi.advanceTimersByTime(60000));
    const oldSignal = listCalls(fetch).at(-1)[1].signal;
    await act(async () => {
      hidden.mockReturnValue(true);
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(oldSignal.aborted).toBe(true);
    await act(async () => vi.advanceTimersByTime(120000));
    expect(listCalls(fetch)).toHaveLength(2);
    pending = false;
    await act(async () => {
      hidden.mockReturnValue(false);
      document.dispatchEvent(new Event("visibilitychange"));
    });
    expect(listCalls(fetch)).toHaveLength(3);
    await act(async () => old.resolve(ok({ accounts: [B] })));
    expect(screen.getByRole("region", { name: "账号 账号A" })).toBeVisible();
    expect(
      screen.queryByRole("region", { name: "账号 账号B" }),
    ).not.toBeInTheDocument();
    pending = true;
    fireEvent.click(screen.getByRole("button", { name: "刷新列表" }));
    const signal = listCalls(fetch).at(-1)[1].signal;
    unmount();
    expect(signal.aborted).toBe(true);
    hidden.mockRestore();
  });

  it("切换页面时保留正在读取的列表，返回后仍能选中原账号", async () => {
    const late = deferred();
    const fetch = service([A]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((url, options) =>
      url === "/api/v1/accounts" ? late.promise : original(url, options),
    );
    render(<App />);
    const signal = listCalls(fetch)[0][1].signal;
    await navigatePage("settings");
    expect(signal.aborted).toBe(false);
    await act(async () =>
      late.resolve(ok({ accounts: [A], legacy_account_id: "A" })),
    );
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A");
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/account/verify")),
    ).toHaveLength(0);
  });

  it("手动检查刷新账号缓存并取消旧列表，迟到响应不能回退刚登录的结果", async () => {
    accountsPage();
    let cached = { ...A, is_logged_in: false, login_checked_at: null };
    const fetch = service([cached]);
    const original = fetch.getMockImplementation();
    const old = deferred();
    let reads = 0;
    fetch.mockImplementation((url, options) => {
      if (url === "/api/v1/accounts") {
        if (++reads === 2) return old.promise;
        return Promise.resolve(
          ok({ accounts: [cached], legacy_account_id: "A" }),
        );
      }
      if (url.endsWith("/account/verify")) {
        cached = A;
        return Promise.resolve(
          ok({
            account_id: "A",
            status: "logged_in",
            is_logged_in: true,
            username: "作者A",
          }),
        );
      }
      return original(url, options);
    });
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    expect(within(row).getByText(/登录状态待检查/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "刷新列表" }));
    const oldSignal = listCalls(fetch).at(-1)[1].signal;
    fireEvent.click(within(row).getByRole("button", { name: "刷新状态" }));
    await within(row).findByText(/已登录/);
    expect(oldSignal.aborted).toBe(true);
    await act(async () =>
      old.resolve(
        ok({
          accounts: [{ ...A, is_logged_in: false }],
          legacy_account_id: "A",
        }),
      ),
    );
    expect(within(row).getByText(/已登录/)).toBeVisible();
    expect(listCalls(fetch)).toHaveLength(3);
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/account/verify")),
    ).toHaveLength(1);
  });

  it("扫码轮询完成后刷新列表一次并停止轮询", async () => {
    vi.useFakeTimers();
    accountsPage();
    let loggedIn = false;
    const fetch = service([{ ...A, is_logged_in: false }]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((url, options) => {
      if (url === "/api/v1/accounts")
        return Promise.resolve(
          ok({
            accounts: [{ ...A, is_logged_in: loggedIn }],
            legacy_account_id: "A",
          }),
        );
      if (url.endsWith("/login/session")) {
        loggedIn = true;
        return Promise.resolve(
          ok({
            account_id: "A",
            is_logged_in: true,
            status: "logged_in",
            username: "作者A",
          }),
        );
      }
      return original(url, options);
    });
    render(<App />);
    await act(async () => {});
    const row = screen.getByRole("region", { name: "账号 账号A" });
    fireEvent.click(within(row).getByRole("button", { name: "重新登录" }));
    await act(async () => {});
    expect(
      screen.getByText(/请在本机弹出的 Chromium 窗口中完成扫码和安全验证/),
    ).toBeVisible();
    await act(async () => vi.advanceTimersByTime(2000));
    expect(
      screen.queryByRole("dialog", { name: "扫码登录 · 账号A" }),
    ).not.toBeInTheDocument();
    expect(within(row).getByText(/已登录/)).toBeVisible();
    expect(listCalls(fetch)).toHaveLength(2);
    await act(async () => vi.advanceTimersByTime(10000));
    expect(listCalls(fetch)).toHaveLength(2);
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/login/session")),
    ).toHaveLength(1);
  });

  it("重置成功刷新缓存，不启动登录检查", async () => {
    accountsPage();
    const fetch = service([A]);
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    fireEvent.click(
      within(row).getByRole("button", { name: "重置浏览器数据" }),
    );
    fireEvent.click(screen.getByRole("button", { name: "确认重置" }));
    await within(row).findByText(/未登录/);
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "重置浏览器数据？" }),
      ).not.toBeInTheDocument(),
    );
    expect(listCalls(fetch)).toHaveLength(2);
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/account/verify")),
    ).toHaveLength(0);
  });
  it("仅有一个账号时自动选择，其他标签页更新最近 ID 不切换本页", async () => {
    service([A]);
    render(<App />);
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A"),
    );
    expect(localStorage.getItem("hongshu-workbench.account.v1")).toBe("A");
    localStorage.setItem("hongshu-workbench.account.v1", "B");
    fireEvent(
      window,
      new StorageEvent("storage", {
        key: "hongshu-workbench.account.v1",
        newValue: "B",
      }),
    );
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A");
  });

  it("已保存 ID 被删除后即使只剩一个账号也不自动切换，仍能设置", async () => {
    localStorage.setItem("hongshu-workbench.account.v1", "removed");
    service([B]);
    render(<App />);
    await screen.findByText(/上次选择的账号已不可用/);
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("尚未选择账号");
    fireEvent.click(screen.getByRole("button", { name: "设置" }));
    await screen.findByRole("heading", { name: "设置", level: 1 });
    expect(localStorage.getItem("hongshu-workbench.account.v1")).toBe(
      "removed",
    );
  });

  it("切换 A/B 后顶部显示当前账号，不触发登录检查", async () => {
    accountsPage();
    const fetch = service();
    render(<App />);
    const rowA = await screen.findByRole("region", { name: "账号 账号A" });
    fireEvent.click(within(rowA).getByRole("button", { name: "切换账号" }));
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A"),
    );
    const rowB = screen.getByRole("region", { name: "账号 账号B" });
    fireEvent.click(within(rowB).getByRole("button", { name: "切换账号" }));
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号B"),
    );
    expect(
      fetch.mock.calls.filter(([url]) => url.endsWith("/account/verify")),
    ).toHaveLength(0);
  });

  it("无账号时从工作台进入账号页，添加后选中并打开扫码窗口", async () => {
    const fetch = service([]);
    render(<App />);
    fireEvent.click(screen.getByRole("button", { name: "账号", exact: true }));
    await screen.findByRole("heading", { name: "账号", level: 1 });
    fireEvent.click(
      screen.getByRole("button", { name: "添加账号", exact: true }),
    );
    fireEvent.change(screen.getByLabelText("账号备注名"), {
      target: { value: "新账号" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存", exact: true }));
    await waitFor(() =>
      expect(
        fetch.mock.calls.some(
          ([url, options]) =>
            url === "/api/v1/login/browser" && options.method === "POST",
        ),
      ).toBe(true),
    );
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("新账号");
    const post = fetch.mock.calls.find(
      ([url, options]) =>
        url === "/api/v1/accounts" && options.method === "POST",
    );
    expect(JSON.parse(post[1].body)).toEqual({ name: "新账号" });
    expect(post[1].headers).not.toHaveProperty("X-XHS-Account-ID");
    const open = fetch.mock.calls.find(
      ([url, options]) =>
        url === "/api/v1/login/browser" && options.method === "POST",
    );
    expect(open[1].headers["X-XHS-Account-ID"]).toBe("C");
    const dialog = await screen.findByRole("dialog", {
      name: "扫码登录 · 新账号",
    });
    expect(dialog).toHaveAttribute("open");
    // 提示经吐司异步渲染，需等待出现。
    expect(
      await within(dialog).findByText(/登录浏览器已在本机弹出/),
    ).toBeVisible();
  });

  it.each(["关闭按钮", "Esc"])(
    "%s 收起扫码弹窗后保留后台会话，继续登录可重新打开并主动结束",
    async (dismiss) => {
      accountsPage();
      const fetch = service([expiredA]);
      render(<App />);
      const row = await screen.findByRole("region", { name: "账号 账号A" });
      fireEvent.click(within(row).getByRole("button", { name: "重新登录" }));
      const dialog = await screen.findByRole("dialog", {
        name: "扫码登录 · 账号A",
      });
      expect(
        await within(dialog).findByText(/登录浏览器已在本机弹出/),
      ).toBeVisible();
      expect(dialog).toHaveAttribute("open");
      expect(
        await within(dialog).findByText("请在登录网页中使用小红书 App 扫码登录。"),
      ).toBeVisible();
      if (dismiss === "Esc") {
        fireEvent(dialog, new Event("cancel", { cancelable: true }));
      } else {
        fireEvent.click(
          within(dialog).getByRole("button", {
            name: "收起登录网页，保留后台登录浏览器",
          }),
        );
      }
      expect(
        screen.queryByRole("dialog", { name: "扫码登录 · 账号A" }),
      ).not.toBeInTheDocument();
      expect(dialog).not.toBeInTheDocument();
      expect(
        fetch.mock.calls.some(([, options]) => options.method === "DELETE"),
      ).toBe(false);

      fireEvent.click(within(row).getByRole("button", { name: "继续登录" }));
      const reopened = await screen.findByRole("dialog", {
        name: "扫码登录 · 账号A",
      });
      expect(
        within(reopened).getByText(/请在本机弹出的 Chromium 窗口中完成扫码/),
      ).toBeVisible();
      const closeButton = within(reopened).getByRole("button", {
        name: "结束登录窗口",
      });
      await waitFor(() => expect(closeButton).toBeEnabled());
      fireEvent.click(closeButton);
      await waitFor(() =>
        expect(
          screen.queryByRole("dialog", { name: "扫码登录 · 账号A" }),
        ).not.toBeInTheDocument(),
      );
      const close = fetch.mock.calls.find(
        ([url, options]) =>
          url === "/api/v1/login/browser?session_id=session-C" &&
          options.method === "DELETE",
      );
      expect(close).toBeDefined();
      expect(close[1].headers["X-XHS-Account-ID"]).toBe("A");
    },
  );

  it("本机登录提示不嵌入远程画面或提供远程显示控件", async () => {
    accountsPage();
    const fetch = service([expiredA]);
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    fireEvent.click(within(row).getByRole("button", { name: "重新登录" }));
    const dialog = await screen.findByRole("dialog", {
      name: "扫码登录 · 账号A",
    });
    expect(
      await within(dialog).findByText(/登录浏览器已在本机弹出/),
    ).toBeVisible();
    expect(
      within(dialog).getByText(/请在本机弹出的 Chromium 窗口中完成扫码和安全验证/),
    ).toBeVisible();
    expect(dialog.querySelector("iframe")).toBeNull();
    expect(
      within(dialog).queryByRole("button", { name: /原始大小|适应窗口/ }),
    ).not.toBeInTheDocument();
    expect(
      within(dialog).queryByRole("link", { name: "在新窗口查看" }),
    ).not.toBeInTheDocument();
    expect(
      fetch.mock.calls.filter(
        ([url, options]) =>
          url === "/api/v1/login/browser" && options.method === "POST",
      ),
    ).toHaveLength(1);
    expect(
      fetch.mock.calls.some(([, options]) => options.method === "DELETE"),
    ).toBe(false);
  });

  it("登录检查失败时在弹窗中提示，确认登录成功后自动收起", async () => {
    accountsPage();
    const fetch = service([expiredA]);
    const original = fetch.getMockImplementation();
    let status = "not_logged_in";
    fetch.mockImplementation((url, options) => {
      if (url === "/api/v1/accounts")
        return Promise.resolve(
          ok({
            accounts: [{ ...expiredA, is_logged_in: status === "logged_in" }],
            legacy_account_id: "A",
          }),
        );
      if (url.endsWith("/account/verify") && status === "error")
        return Promise.resolve({
          ok: false,
          status: 503,
          json: async () => ({ success: false, message: "暂时无法检查登录" }),
        });
      if (url.endsWith("/account/verify") && status === "logged_in")
        return Promise.resolve(
          ok({
            account_id: "A",
            status: "logged_in",
            is_logged_in: true,
            username: "作者A",
          }),
        );
      return original(url, options);
    });
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    fireEvent.click(within(row).getByRole("button", { name: "重新登录" }));
    const dialog = await screen.findByRole("dialog", {
      name: "扫码登录 · 账号A",
    });
    await within(dialog).findByText(/登录浏览器已在本机弹出/);
    status = "error";
    fireEvent.click(
      within(dialog).getByRole("button", { name: "检查登录状态" }),
    );
    expect(await within(dialog).findByText(/暂时无法检查登录/)).toBeVisible();
    status = "logged_in";
    fireEvent.click(
      within(dialog).getByRole("button", { name: "检查登录状态" }),
    );
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "扫码登录 · 账号A" }),
      ).not.toBeInTheDocument(),
    );
    expect(await screen.findByText(/小红书登录成功，登录信息已保存/)).toBeVisible();
    fireEvent.click(within(row).getByRole("button", { name: "刷新状态" }));
    await waitFor(() =>
      expect(
        within(row).getByRole("button", { name: "刷新状态" }),
      ).toBeEnabled(),
    );
    expect(within(row).getByText(/已登录/)).toBeVisible();
    expect(
      screen.queryByRole("dialog", { name: "扫码登录 · 账号A" }),
    ).not.toBeInTheDocument();
  });

  it("令牌变化重新加载账号，旧列表响应不能替换新令牌下的选择", async () => {
    let resolveOld;
    const old = new Promise((resolve) => {
      resolveOld = resolve;
    });
    const fetch = service([B]);
    const original = fetch.getMockImplementation();
    fetch.mockImplementation((url, options) =>
      url === "/api/v1/accounts" && !options.headers.Authorization
        ? old
        : original(url, options),
    );
    render(<App />);
    fireEvent.click(screen.getByRole("button", { name: "设置" }));
    await screen.findByRole("heading", { name: "设置", level: 1 });
    fireEvent.change(screen.getByLabelText("工作台访问令牌"), {
      target: { value: "new-token" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号B"),
    );
    resolveOld(ok({ accounts: [A], legacy_account_id: "A" }));
    await waitFor(() =>
      expect(
        fetch.mock.calls.filter(([url]) => url === "/api/v1/accounts"),
      ).toHaveLength(2),
    );
    expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号B");
    const requests = fetch.mock.calls.filter(
      ([url]) => url === "/api/v1/accounts",
    );
    expect(requests[0][1].signal.aborted).toBe(true);
    expect(requests[1][1].headers.Authorization).toBe("Bearer new-token");
  });

  it("清空模型配置先确认共享范围，确认后调用全局接口并保留访问令牌", async () => {
    history.replaceState(null, "", "/#settings");
    localStorage.setItem("hongshu-workbench.token.v1", "service-token");
    const fetch = service([A]);
    render(<App />);
    const clear = await screen.findByRole("button", { name: "清空模型配置" });
    await waitFor(() => expect(clear).toBeEnabled());
    fireEvent.click(clear);
    let dialog = await screen.findByRole("dialog", {
      name: "清空服务端模型配置？",
    });
    expect(
      within(dialog).getByText(/所有使用此工作台的浏览器都会受到影响/),
    ).toBeVisible();
    expect(
      fetch.mock.calls.some(([, options]) => options.method === "DELETE"),
    ).toBe(false);
    fireEvent.click(
      within(dialog).getByRole("button", { name: "取消", exact: true }),
    );
    expect(
      screen.queryByRole("dialog", { name: "清空服务端模型配置？" }),
    ).not.toBeInTheDocument();
    fireEvent.click(clear);
    dialog = await screen.findByRole("dialog", {
      name: "清空服务端模型配置？",
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "确认清空" }));
    await waitFor(() =>
      expect(
        screen.queryByRole("dialog", { name: "清空服务端模型配置？" }),
      ).not.toBeInTheDocument(),
    );
    const request = fetch.mock.calls.find(
      ([path, options]) =>
        path === "/api/v1/settings" && options.method === "DELETE",
    );
    expect(request[1].headers.Authorization).toBe("Bearer service-token");
    expect(request[1].headers).not.toHaveProperty("X-XHS-Account-ID");
    expect(localStorage.getItem("hongshu-workbench.token.v1")).toBe(
      "service-token",
    );
  });

  it("重置和移除先说明范围并确认，删除当前账号后不自动选择其他账号", async () => {
    accountsPage();
    localStorage.setItem("hongshu-workbench.account.v1", "A");
    const fetch = service();
    localStorage.setItem("hongshu-workbench.draft.v1:A", "legacy");
    render(<App />);
    const row = await screen.findByRole("region", { name: "账号 账号A" });
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent("账号A"),
    );
    fireEvent.click(
      within(row).getByRole("button", { name: "重置浏览器数据" }),
    );
    expect(
      screen.getByText(/Cookie、站点存储、缓存、权限和配置/),
    ).toBeVisible();
    expect(
      fetch.mock.calls.some(([url]) => url.includes("reset-profile")),
    ).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "取消", exact: true }));
    fireEvent.click(
      within(row).getByRole("button", { name: "移除", exact: true }),
    );
    expect(screen.getByText(/下载文件、托管图片/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "确认移除" }));
    await waitFor(() =>
      expect(screen.getByLabelText("当前账号")).toHaveTextContent(
        "尚未选择账号",
      ),
    );
    expect(localStorage.getItem("hongshu-workbench.draft.v1:A")).toBeNull();
    expect(localStorage.getItem("hongshu-workbench.account.v1")).toBe("A");
    expect(
      fetch.mock.calls.some(
        ([url, options]) =>
          url === "/api/v1/accounts/A" && options.method === "DELETE",
      ),
    ).toBe(true);
  });
});

import { act, fireEvent, render as renderUI, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import Schedules from "./Schedules.jsx";
import { NotificationHost } from "./notifications.jsx";

const accounts = [{ id: "A", name: "账号A", user_id: "user-A" }, { id: "B", name: "账号B", user_id: "user-B" }];
const job = (changes = {}) => ({
  id: "s1", name: "早餐计划", account_id: "A", account_name: "账号A", prompt: "早餐",
  cron: "30 8 * * 1", timezone: "Asia/Shanghai",
  enabled: true, publication_type: "image", next_run_at: "2026-11-16T00:30:00Z", ...changes,
});
const run = (changes = {}) => ({
  id: "r1", schedule_id: "s1", account_id: "A", account_name: "账号A", status: "succeeded", stage: "finished",
  title: "本次早餐", content: "完整的正文", tags: ["早餐"], sources: [], scheduled_at: "2026-11-14T00:30:00Z", ...changes,
});
const runs = (items = [], total = items.length) => ({ runs: items, total, page: 1, page_size: 20 });
const deferred = () => {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
};
function Notifications({ children }) { return <>{children}<NotificationHost /></>; }
const render = (ui) => renderUI(ui, { wrapper: Notifications });
const choiceLabels = {
  发布账号: { A: "账号A", B: "账号B" },
  发布类型: { image: "图文", long_text: "长文 · 原生文字排版" },
  配图张数: Object.fromEntries(Array.from({ length: 9 }, (_, i) => [i + 1, `${i + 1} 张`])),
  执行频率: { hourly: "每小时", tenMinutes: "每 10 分钟", daily: "每天", weekly: "每周", monthly: "每月", custom: "自定义 Cron" },
  星期: { 0: "周日", 1: "周一", 2: "周二", 3: "周三", 4: "周四", 5: "周五", 6: "周六" },
};
const change = (label, value) => {
  const field = screen.getByLabelText(label);
  if (choiceLabels[label]) {
    fireEvent.click(field);
    fireEvent.click(screen.getByRole("option", { name: choiceLabels[label][value], exact: true }));
  } else fireEvent.change(field, { target: { value } });
};


describe("定时计划用户操作", () => {
  it.each(["", "周五早餐"])("名称选填，不试写也可以保存并启用：%s", async (name) => {
    const api = vi.fn(async (path, options) => options.method === "POST" ? { schedule: job(options.body) } : { schedules: [] });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    await screen.findByText("还没有定时计划");
    vi.spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions").mockReturnValue({ timeZone: "Asia/Tokyo" });
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "新增定时计划" }));
    const dialog = screen.getByRole("dialog", { name: "新增定时计划" });
    expect(within(dialog).getByLabelText("创作提示词")).toHaveValue("");
    expect(within(dialog).getByRole("complementary", { name: "试写预览" })).toBeVisible();
    change("计划名称（选填）", name);
    change("发布账号", "B");
    change("创作提示词", "早餐食谱");
    change("执行频率", "weekly");
    change("星期", "5");
    change("执行时间", "07:45");
    expect(screen.queryByLabelText("时区")).not.toBeInTheDocument();
    expect(screen.getByLabelText("配图张数")).toHaveTextContent("1 张");
    fireEvent.click(screen.getByLabelText("配图张数"));
    expect(screen.getAllByRole("option").map((option) => option.textContent)).toEqual(Object.values(choiceLabels.配图张数));
    fireEvent.click(screen.getByRole("option", { name: "9 张" }));
    fireEvent.click(screen.getByRole("button", { name: "保存并启用" }));
    await waitFor(() => expect(api.mock.calls.find(([path, options]) => path === "/schedules" && options.method === "POST")?.[1].body).toEqual({
      name, account_id: "B", prompt: "早餐食谱",
      cron: "45 7 * * 5", timezone: "Asia/Tokyo", enabled: true, publication_type: "image", image_count: 9,
    }));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(api.mock.calls.every(([path]) => ["/schedules", "/schedules/next"].includes(path))).toBe(true);
  });

  it.each([
    ["5 6 * * *", "daily"],
    ["30 8 * * 1", "weekly"],
    ["0 9 31 * *", "monthly"],
    ["0 * * * *", "hourly"],
    ["*/10 * * * *", "tenMinutes"],
    ["15 * * * *", "custom"],
    ["*/10 * * * 1-5", "custom"],
    ["*/15 8-18 * * 1-5", "custom"],
  ])("编辑 %s 时识别频率且保持执行规则", async (cron, mode) => {
    const schedule = job({ cron, prompt: "旧提示词", image_count: 4 });
    const api = vi.fn(async (path, options) => options.method === "PUT" ? { schedule: { ...schedule, ...options.body } } : { schedules: [schedule] });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑", exact: true }));
    expect(screen.getByLabelText("执行频率")).toHaveTextContent(choiceLabels.执行频率[mode]);
    expect(screen.getByLabelText("配图张数")).toHaveTextContent("4 张");
    expect(within(screen.getByRole("dialog", { name: "编辑定时计划" })).getByLabelText("创作提示词")).toHaveValue("旧提示词");
    change("创作提示词", "新提示词");
    change("计划名称（选填）", "修改名称");
    fireEvent.click(screen.getByRole("button", { name: "保存并启用" }));
    await waitFor(() => expect(api.mock.calls.find(([, options]) => options.method === "PUT")?.[1].body).toEqual({
      name: "修改名称", account_id: "A", prompt: "新提示词", cron, timezone: "Asia/Shanghai", enabled: true, publication_type: "image", image_count: 4,
    }));
  });

  it.each([["hourly", "0 * * * *"], ["tenMinutes", "*/10 * * * *"]])("新建 %s 计划时预览和保存使用同一频率", async (mode, cron) => {
    let stored;
    const api = vi.fn(async (path, options) => {
      if (path === "/schedules/next") return { next_run_at: "2027-01-01T12:00:00Z" };
      if (options.method === "POST") {
        stored = job(options.body);
        return { schedule: stored };
      }
      return { schedules: stored ? [stored] : [] };
    });
    render(<Schedules api={api} token="key" active accounts={accounts} createRequest={1} />);
    change("创作提示词", "早餐");
    change("执行频率", mode);
    expect(screen.queryByLabelText("执行时间")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Cron 表达式")).not.toBeInTheDocument();
    await waitFor(() => expect(api).toHaveBeenCalledWith("/schedules/next", expect.objectContaining({ body: expect.objectContaining({ cron }) })));
    fireEvent.click(screen.getByRole("button", { name: "保存为暂停" }));
    const record = await screen.findByRole("article", { name: /定时计划/ });
    expect(record).toHaveTextContent(choiceLabels.执行频率[mode]);
    expect(stored).toMatchObject({ cron, enabled: false });
  });

  it("已有长文计划的列表不要求生图模型，新建图文时才提示", async () => {
    const api = vi.fn().mockResolvedValue({ schedules: [job({ publication_type: "long_text" })] });
    const settings = { text: { base_url: "https://example.test/v1", model: "fixture", has_api_key: true } };
    render(<Schedules api={api} token="key" active accounts={accounts} settings={settings} />);
    await screen.findByRole("article", { name: "定时计划：早餐计划" });
    expect(screen.queryByRole("link", { name: "设置" })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "新增定时计划" }));
    expect(screen.getByRole("link", { name: "设置" }).parentElement).toHaveTextContent("请先到设置中配置生图模型。");
  });

  it("按发布类型提示缺少的模型，模型齐全后才提示添加账号", async () => {
    const api = vi.fn().mockResolvedValue({ schedules: [] });
    const model = { base_url: "https://example.test/v1", model: "fixture", has_api_key: true };
    const props = { api, token: "key", active: true, accounts: [], createRequest: 1 };
    const view = render(<Schedules {...props} settings={{ image: model }} />);
    await screen.findByRole("heading", { name: "新增定时计划" });
    const warning = () => view.container.querySelector(".schedule-warning");
    change("创作提示词", "晚餐");
    expect(screen.getByRole("button", { name: "试写一篇" })).toBeDisabled();
    expect(warning()).toHaveTextContent("请先到设置中配置文字模型。");
    expect(screen.queryByRole("link", { name: "添加账号" })).not.toBeInTheDocument();
    view.rerender(<Schedules {...props} settings={{ text: model, image: { ...model, has_api_key: false } }} />);
    expect(warning()).toHaveTextContent("请先到设置中配置生图模型。");
    expect(screen.getByRole("button", { name: "试写一篇" })).toBeDisabled();
    change("发布类型", "long_text");
    expect(screen.getByRole("button", { name: "试写一篇" })).toBeEnabled();
    expect(warning()).toHaveTextContent("试写无需添加账号，保存计划请先添加账号。");
    expect(screen.getByRole("link", { name: "添加账号" })).toHaveAttribute("href", "#accounts");
    expect(screen.queryByRole("link", { name: "设置" })).not.toBeInTheDocument();
    view.rerender(<Schedules {...props} accounts={accounts} settings={{ text: model }} />);
    expect(warning()).toBeNull();
  });

  it("无法读取电脑时区时不猜测执行时间，重新新建会重新读取时区", async () => {
    const zone = vi.spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions").mockReturnValue({});
    const api = vi.fn(async (path) => path === "/schedules/next" ? { next_run_at: "2027-01-01T09:00:00Z" } : { schedules: [] });
    render(<Schedules api={api} token="token" accounts={accounts} active createRequest={1} />);
    change("创作提示词", "早餐");
    expect(screen.getByRole("button", { name: "保存为暂停" })).toBeDisabled();
    expect(screen.getByText(/无法读取时区/)).toBeVisible();
    zone.mockReturnValue({ timeZone: "Europe/Paris" });
    fireEvent.click(screen.getByRole("button", { name: "关闭计划编辑窗口" }));
    fireEvent.click(screen.getByRole("button", { name: "新增定时计划" }));
    await waitFor(() => expect(api).toHaveBeenCalledWith("/schedules/next", expect.objectContaining({ body: { cron: "0 9 * * *", timezone: "Europe/Paris" } })));
    expect(api.mock.calls.filter(([path]) => path === "/schedules/next")).toHaveLength(1);
  });

  it("未绑定账号只能保存暂停计划，绑定后无需当前登录状态即可启用", async () => {
    const api = vi.fn(async (path, options) => options.method === "POST" ? { schedule: job(options.body) } : { schedules: [] });
    render(<Schedules api={api} token="token" active settings={{}} accounts={[{ id: "A", name: "未绑定账号" }]} />);
    await screen.findByText("还没有定时计划");
    fireEvent.click(screen.getByRole("button", { name: "新增定时计划" }));
    change("计划名称（选填）", "暂停计划"); change("创作提示词", "早餐");
    expect(screen.getByRole("button", { name: "保存并启用" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "保存为暂停" }));
    await waitFor(() => expect(api.mock.calls.find(([path, options]) => path === "/schedules" && options.method === "POST")?.[1].body.enabled).toBe(false));
  });

  it.each([false, true])("没有选中账号时可试写但不能保存或启用（已有账号：%s）", async (hasAccounts) => {
    const api = vi.fn(async (path) => path === "/schedules/preview"
      ? { title: "匿名早餐示例", content: "做法" } : { schedules: [] });
    render(<Schedules api={api} token="key" accounts={hasAccounts ? accounts : []} active createRequest={1} />);
    if (hasAccounts) {
      fireEvent.click(screen.getByLabelText("发布账号"));
      fireEvent.click(screen.getByRole("option", { name: "请选择账号" }));
    }
    expect(screen.getByRole("button", { name: "试写一篇" })).toBeDisabled();
    change("创作提示词", "写一个做早餐的教程");
    const trial = screen.getByRole("button", { name: "试写一篇" });
    expect(trial).toBeEnabled();
    fireEvent.click(trial);
    expect(await screen.findByRole("heading", { name: "匿名早餐示例" })).toBeVisible();
    expect(api.mock.calls.find(([path]) => path === "/schedules/preview")[1].body).toEqual({ prompt: "写一个做早餐的教程", publication_type: "image", image_count: 1 });
    expect(screen.getByRole("button", { name: "保存为暂停" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "保存并启用" })).toBeDisabled();
    expect(api.mock.calls.some(([path, opts]) => path === "/schedules" && opts.method === "POST")).toBe(false);
  });

  it("试写只发送创作参数，防止重复请求，不保存也不发布", async () => {
    const trial = deferred();
    const api = vi.fn(async (path) => path === "/schedules/preview" ? trial.promise : { schedules: [] });
    render(<Schedules api={api} token="key" accounts={accounts} active createRequest={1} />);
    const trialArea = () => screen.getByRole("complementary", { name: "试写预览" });
    const placeholder = within(trialArea()).getByRole("figure", { name: "只读笔记预览" });
    expect(placeholder).toHaveTextContent("把生活的灵感装进一篇笔记");
    expect(placeholder).toHaveTextContent("你的下一篇好笔记");
    expect(placeholder).toHaveTextContent("说点什么…");
    expect(placeholder).toHaveTextContent("排版占位 · 未生成");
    expect(trialArea()).toHaveTextContent("生图服务");
    const button = within(trialArea()).getByRole("button", { name: "试写一篇" });
    expect(button.form).toBeNull();
    expect(button).toHaveAttribute("type", "button");
    expect(button).toBeDisabled();
    change("创作提示词", "  写一道家常菜  ");
    change("发布账号", "B");
    change("配图张数", 2);
    const tryAgain = screen.getByRole("button", { name: "试写一篇" });
    const phone = within(trialArea()).getByRole("figure", { name: "只读笔记预览" });
    fireEvent.click(tryAgain); fireEvent.click(tryAgain);
    expect(tryAgain).toBeDisabled();
    expect(phone).toBeVisible();
    expect(within(trialArea()).queryByText("正在试写…")).not.toBeInTheDocument();
    expect(await screen.findByRole("status")).toHaveTextContent("正在试写…");
    const writes = () => api.mock.calls.filter(([path, options]) => options.method && path !== "/schedules/next");
    expect(writes()).toEqual([["/schedules/preview", expect.objectContaining({ token: "key", method: "POST", body: {
      prompt: "写一道家常菜", account_id: "B", publication_type: "image", image_count: 2,
    } })]]);
    expect(screen.getByRole("button", { name: "保存并启用" })).toBeEnabled();
    await act(async () => trial.resolve({ title: "一道家常菜", content: "正文", tags: ["美食"], image_data_urls: ["data:image/png;base64,AA==", "data:image/png;base64,AQ=="] }));
    const note = within(trialArea()).getByRole("figure", { name: "只读笔记预览" });
    expect(note).toBe(phone);
    expect(note).not.toHaveTextContent("排版占位");
    expect(note).toHaveTextContent("一道家常菜");
    expect(within(note).getByRole("img", { name: "试写配图 1" })).toHaveAttribute("src", "data:image/png;base64,AA==");
    fireEvent.click(within(note).getByRole("button", { name: "预览下一张配图" }));
    expect(within(note).getByRole("img", { name: "试写配图 2" })).toHaveAttribute("src", "data:image/png;base64,AQ==");
    change("配图张数", 1);
    expect(trialArea()).toHaveTextContent("排版占位 · 未生成");
    expect(screen.queryByText("一道家常菜")).not.toBeInTheDocument();
    expect(writes()).toHaveLength(1);
  });

  it.each(["提示词", "账号", "格式", "张数", "切换计划", "取消", "令牌", "重新新建"])("%s 变化后丢弃迟到的试写结果", async (reason) => {
    const old = deferred();
    const api = vi.fn(async (path) => path === "/schedules/preview" ? old.promise : { schedules: [job()] });
    const props = { api, token: "key", active: true, accounts, createRequest: 1 };
    const view = render(<Schedules {...props} />);
    change("创作提示词", "旧提示词");
    fireEvent.click(screen.getByRole("button", { name: "试写一篇" }));
    const signal = api.mock.calls.find(([path]) => path === "/schedules/preview")[1].signal;
    if (reason === "提示词") { change("创作提示词", "新"); change("创作提示词", "旧提示词"); }
    if (reason === "账号") change("发布账号", "B");
    if (reason === "张数") change("配图张数", 2);
    if (reason === "格式") change("发布类型", "long_text");
    if (reason === "切换计划") {
      fireEvent(screen.getByRole("dialog", { name: "新增定时计划" }), new Event("cancel", { cancelable: true }));
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      fireEvent.click(await screen.findByRole("button", { name: "编辑", exact: true }));
    }
    if (reason === "取消") fireEvent.click(screen.getByRole("button", { name: "取消编辑" }));
    if (reason === "令牌") view.rerender(<Schedules {...props} token="new" />);
    if (reason === "重新新建") { view.rerender(<Schedules {...props} createRequest={2} />); expect(screen.getByLabelText("创作提示词")).toHaveValue(""); }
    expect(signal.aborted).toBe(true);
    await act(async () => old.resolve({ title: "迟到的试写", content: "不应显示" }));
    expect(screen.queryByText("迟到的试写")).not.toBeInTheDocument();
  });

  it("按后端返回的下次时间和计划时区显示，旧规则响应不能覆盖", async () => {
    const old = deferred();
    const api = vi.fn(async (path, options) => {
      if (path !== "/schedules/next") return { schedules: [job()] };
      return options.body.cron === "30 8 * * 1" ? old.promise : { next_run_at: "2027-02-05T22:15:00Z" };
    });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑", exact: true }));
    await waitFor(() => expect(api).toHaveBeenCalledWith("/schedules/next", expect.objectContaining({ method: "POST", body: { cron: "30 8 * * 1", timezone: "Asia/Shanghai" } })));
    change("执行时间", "10:00");
    const expected = new Date("2027-02-05T22:15:00Z").toLocaleString("zh-CN", { timeZone: "Asia/Shanghai", hour12: false });
    expect(await screen.findByText(`${expected}（Asia/Shanghai）`)).toBeVisible();
    await act(async () => old.resolve({ next_run_at: "2028-01-01T01:30:00Z" }));
    expect(screen.getByText(`${expected}（Asia/Shanghai）`)).toHaveAttribute("datetime", "2027-02-05T22:15:00Z");
  });

  it("切换执行记录和分页时丢弃旧响应，保留完整正文与参考", async () => {
    const old = deferred();
    const fullText = "参考第一段\n参考第二段";
    const api = vi.fn(async (path) => {
      if (path === "/schedules") return { schedules: [job(), job({ id: "s2", name: "晚餐计划" })] };
      if (path.includes("s1/runs")) return old.promise;
      if (path.includes("page=2")) return runs([run({ id: "r2", title: "第二页记录" })], 21);
      return runs([run({ title: "晚餐记录", sources: [{ feed_id: "f1", title: "完整参考", content: fullText, author: "作者" }] })], 21);
    });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    const first = await screen.findByRole("article", { name: "定时计划：早餐计划" });
    fireEvent.click(within(first).getByRole("button", { name: "详情与执行记录" }));
    await waitFor(() => expect(api.mock.calls.some(([path]) => path.includes("s1/runs"))).toBe(true));
    fireEvent.click(within(screen.getByRole("article", { name: "定时计划：晚餐计划" })).getByRole("button", { name: "详情与执行记录" }));
    await screen.findByRole("article", { name: "执行记录：晚餐记录" });
    fireEvent.click(screen.getByText("完整参考（1 篇）"));
    expect(screen.getByText("参考第一段 参考第二段")).toHaveTextContent("参考第一段 参考第二段");
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    await screen.findByRole("article", { name: "执行记录：第二页记录" });
    expect(screen.queryByText(/^完整参考/)).not.toBeInTheDocument();
    await act(async () => old.resolve(runs([run({ title: "不应出现的旧记录" })])));
    expect(screen.queryByText("不应出现的旧记录")).not.toBeInTheDocument();
    expect(screen.getByText("第 2 / 2 页 · 共 21 次")).toBeVisible();
  });

  it("切换令牌会清空表单及选择，旧保存响应不能影响新页面", async () => {
    const saving = deferred();
    const api = vi.fn(async (path, options) => {
      if (options.method === "PUT") return saving.promise;
      return { schedules: [job({ name: options.token === "old" ? "旧令牌任务" : "新令牌任务" })] };
    });
    const view = render(<Schedules api={api} token="old" active accounts={accounts} />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑", exact: true }));
    fireEvent.click(screen.getByRole("button", { name: "保存并启用" }));
    const request = api.mock.calls.find(([, options]) => options.method === "PUT")[1];
    view.rerender(<Schedules api={api} token="new" active accounts={accounts} />);
    await screen.findByRole("article", { name: "定时计划：新令牌任务" });
    expect(request.signal.aborted).toBe(true);
    await act(async () => saving.resolve({ schedule: job() }));
    expect(screen.queryByRole("heading", { name: "编辑定时计划" })).not.toBeInTheDocument();
    expect(screen.queryByText("定时计划已保存，将按计划自动发布。")).not.toBeInTheDocument();
    expect(screen.queryByRole("article", { name: "定时计划：旧令牌任务" })).not.toBeInTheDocument();
  });

  it("离开页面停止轮询，返回重新读取并忽略已取消的旧请求", async () => {
    const old = deferred();
    const api = vi.fn().mockReturnValueOnce(old.promise).mockResolvedValue({ schedules: [job({ name: "重新读取的任务" })] });
    const view = render(<Schedules api={api} token="token" active accounts={accounts} />);
    const signal = api.mock.calls[0][1].signal;
    view.rerender(<Schedules api={api} token="token" active={false} accounts={accounts} />);
    expect(signal.aborted).toBe(true);
    vi.useFakeTimers();
    await act(async () => vi.advanceTimersByTimeAsync(15000));
    expect(api).toHaveBeenCalledTimes(1);
    vi.useRealTimers();
    view.rerender(<Schedules api={api} token="token" active accounts={accounts} />);
    await screen.findByRole("article", { name: "定时计划：重新读取的任务" });
    await act(async () => old.resolve({ schedules: [job({ name: "旧请求任务" })] }));
    expect(screen.queryByRole("article", { name: "定时计划：旧请求任务" })).not.toBeInTheDocument();
  });
  it("长文编辑与启停保留发布类型和创作要求", async () => {
    let schedule = job({ prompt: "旧提示词" });
    const api = vi.fn(async (path, options) => {
      if (options.method === "PUT") {
        schedule = { ...schedule, ...options.body };
        return { schedule };
      }
      return { schedules: [schedule] };
    });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    fireEvent.click(await screen.findByRole("button", { name: "编辑", exact: true }));
    expect(screen.getByLabelText("发布类型")).toHaveTextContent(choiceLabels.发布类型.image);
    change("配图张数", 9);
    change("发布类型", "long_text");
    expect(screen.queryByLabelText("配图张数")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "试写一篇" }));
    expect(api.mock.calls.find(([path]) => path === "/schedules/preview")[1].body).toMatchObject({ publication_type: "long_text", image_count: 0 });
    fireEvent.click(screen.getByRole("button", { name: "保存并启用" }));
    await waitFor(() => expect(screen.queryByLabelText("发布类型")).not.toBeInTheDocument());
    fireEvent.click(screen.getByRole("button", { name: "编辑", exact: true }));
    expect(screen.getByLabelText("发布类型")).toHaveTextContent(choiceLabels.发布类型.long_text);
    fireEvent.click(screen.getByRole("button", { name: "取消编辑" }));
    fireEvent.click(screen.getByRole("button", { name: "暂停", exact: true }));
    await waitFor(() => expect(api.mock.calls.filter(([, options]) => options.method === "PUT").at(-1)[1].body).toEqual({
      name: "早餐计划", account_id: "A", prompt: "旧提示词", cron: "30 8 * * 1", timezone: "Asia/Shanghai", publication_type: "long_text", image_count: 0, enabled: false,
    }));
    fireEvent.click(await screen.findByRole("button", { name: "启用", exact: true }));
    await waitFor(() => expect(api.mock.calls.filter(([, options]) => options.method === "PUT").at(-1)[1].body).toEqual({
      name: "早餐计划", account_id: "A", prompt: "旧提示词", cron: "30 8 * * 1", timezone: "Asia/Shanghai", publication_type: "long_text", image_count: 0, enabled: true,
    }));
  });

  it.each(["failed", "skipped"])("展示配置问题并重试 %s 执行后刷新详情", async (status) => {
    let schedule = job({ enabled: false, last_run_id: "failed-run", last_run_status: status, last_run_error: "生图失败", configuration_error: "请配置生图模型", retry_allowed: true });
    const api = vi.fn(async (path) => {
      if (path.endsWith("/retry")) {
        schedule = { ...schedule, active_run_id: "new-run", last_run_id: "new-run", last_run_status: "running", retry_allowed: false };
        return { run: run({ id: "new-run", status: "running", retry_of_id: "failed-run" }) };
      }
      if (path.includes("/runs?")) return runs([run({ id: "new-run", title: "重试笔记", status: "running", stage: "imaging", retry_of_id: "failed-run" })]);
      return { schedules: [schedule] };
    });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    expect(await screen.findByText(/配置问题：请配置生图模型/)).toBeVisible();
    expect(screen.getByText("最近执行说明：生图失败")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "重试最近执行" }));
    const record = await screen.findByRole("article", { name: "执行记录：重试笔记" });
    expect(record).toHaveTextContent("生成配图");
    expect(record).toHaveTextContent("重试来源：failed-run");
    expect(api.mock.calls.find(([path]) => path.endsWith("/retry"))).toEqual(["/schedules/s1/retry", expect.objectContaining({ method: "POST", token: "token", body: { run_id: "failed-run" } })]);
    expect(screen.queryByRole("button", { name: "重试最近执行" })).not.toBeInTheDocument();
    expect(within(screen.getByRole("article", { name: "定时计划：早餐计划" })).getByRole("button", { name: "启用", exact: true })).toBeEnabled();
  });

  it.each([
    { last_run_status: "failed" },
    { last_run_status: "skipped", retry_allowed: false },
    { last_run_status: "uncertain", retry_allowed: true },
    { last_run_status: "succeeded", retry_allowed: true },
    { last_run_status: "failed", retry_allowed: true, active_run_id: "active" },
  ])("服务未允许或存在执行风险时不提供重试：%j", async (state) => {
    const api = vi.fn().mockResolvedValue({ schedules: [job({ last_run_id: "last", ...state })] });
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    await screen.findByRole("article", { name: "定时计划：早餐计划" });
    expect(screen.queryByRole("button", { name: "重试最近执行" })).not.toBeInTheDocument();
  });

  it("历史图片按执行账号读取blob，关闭详情释放且不接受迟到图片", async () => {
    const late = deferred();
    const api = vi.fn(async (path) => {
      if (path === "/schedules") return { schedules: [job()] };
      if (path === "/images/image-1") return new Blob(["image"], { type: "image/png" });
      if (path === "/images/image-2") return late.promise;
      return runs([run({ account_id: "B", images: ["image-1", "image-2"] })]);
    });
    render(<Schedules api={api} token="private-token" active accounts={accounts} />);
    const trigger = await screen.findByRole("button", { name: "详情与执行记录" });
    fireEvent.click(trigger);
    expect(screen.getByRole("heading", { name: "早餐计划 · 执行记录" })).toHaveFocus();
    const expand = await screen.findByText("笔记预览");
    expect(api.mock.calls.some(([path]) => path.startsWith("/images/"))).toBe(false);
    fireEvent.click(expand);
    const image = await screen.findByRole("img", { name: "笔记配图 1" });
    expect(image).toHaveAttribute("src", "blob:preview");
    expect(api.mock.calls.find(([path]) => path === "/images/image-1")?.[1]).toMatchObject({ accountId: "B", token: "private-token", blob: true });
    expect(api.mock.calls.some(([path]) => path === "/images/image-2")).toBe(false);
    fireEvent.click(screen.getByRole("button", { name: "预览下一张配图" }));
    const pending = api.mock.calls.find(([path]) => path === "/images/image-2")[1];
    fireEvent.click(screen.getByRole("button", { name: "关闭详情" }));
    expect(screen.queryByRole("region", { name: "早餐计划 · 执行记录" })).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
    expect(pending.signal.aborted).toBe(true);
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:preview");
    await act(async () => late.resolve(new Blob(["late"], { type: "image/png" })));
    expect(URL.createObjectURL).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });
  it.each([false, true])("执行记录打开笔记并反馈复制结果，失败=%s", async (fails) => {
    const url = "https://www.xiaohongshu.com/explore/abc123?xsec_token=token";
    const writeText = vi.fn(() => fails ? Promise.reject(new Error("denied")) : Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    try {
      const api = vi.fn(async (path) => path === "/schedules" ? { schedules: [job()] } : runs([run({ result: { title: "本次早餐", content: "完整的正文", note_id: "abc123", note_url: url } })]));
      render(<Schedules api={api} token="token" active accounts={accounts} />);
      fireEvent.click(await screen.findByRole("button", { name: "详情与执行记录" }));
      const link = await screen.findByRole("link", { name: "打开笔记" });
      expect(link).toHaveAttribute("href", url);
      expect(link).toHaveAttribute("target", "_blank");
      fireEvent.click(screen.getByText("笔记预览"));
      expect(await screen.findByText("完整的正文")).toBeVisible();
      expect(screen.getAllByText("完整的正文")).toHaveLength(1);
      fireEvent.click(screen.getByRole("button", { name: "复制链接" }));
      expect(writeText).toHaveBeenCalledWith(url);
      expect(await screen.findByRole(fails ? "alert" : "status")).toBeVisible();
    } finally { vi.unstubAllGlobals(); }
  });

  it.each([
    undefined,
    { note_link_error: "发布页未返回笔记地址" },
    { note_url: "javascript:alert(1)" },
    { note_url: "data:text/html,hello" },
    { note_url: "https://evil.test/explore/abc123" },
    { note_url: "https://www.xiaohongshu.com/explore/abc123", note_id: "other" },
  ])("历史与无有效链接执行仍保留发布结果：%j", async (result) => {
    const api = vi.fn(async (path) => path === "/schedules" ? { schedules: [job()] } : runs([run({ result })]));
    render(<Schedules api={api} token="token" active accounts={accounts} />);
    fireEvent.click(await screen.findByRole("button", { name: "详情与执行记录" }));
    const record = await screen.findByRole("article", { name: "执行记录：本次早餐" });
    fireEvent.click(within(record).getByText("笔记预览"));
    expect(await within(record).findByText("完整的正文")).toBeVisible();
    expect(within(record).getByText("发布成功", { exact: true })).toBeVisible();
    expect(within(record).queryByRole("link", { name: "打开笔记" })).not.toBeInTheDocument();
    expect(within(record).queryByRole("button", { name: "复制链接" })).not.toBeInTheDocument();
    if (result?.note_link_error) expect(within(record).getByText(new RegExp(result.note_link_error))).toBeVisible();
  });

  it("切换执行记录后忽略上一页迟到的复制结果", async () => {
    const copying = deferred();
    vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn(() => copying.promise) } });
    try {
      const api = vi.fn(async (path) => {
        if (path === "/schedules") return { schedules: [job()] };
        if (path.includes("page=2")) return runs([run({ id: "r2", title: "后续记录" })], 21);
        return runs([run({ result: { note_url: "https://www.xiaohongshu.com/explore/abc123" } })], 21);
      });
      render(<Schedules api={api} token="token" active accounts={accounts} />);
      fireEvent.click(await screen.findByRole("button", { name: "详情与执行记录" }));
      fireEvent.click(await screen.findByRole("button", { name: "复制链接" }));
      fireEvent.click(screen.getByRole("button", { name: "下一页" }));
      await screen.findByRole("article", { name: "执行记录：后续记录" });
      await act(async () => copying.resolve());
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    } finally { vi.unstubAllGlobals(); }
  });
});

import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { it, expect, vi } from "vitest";
import Overview from "./Overview.jsx";

const empty = {
  plans: 0,
  enabled_plans: 0,
  published_last_7_days: 0,
  total: 0,
  upcoming: [],
  needs_review: [],
  records: [],
};
const wrap = (overview) => ({ page: 1, page_size: 10, overview });
it("空工作台引导创建计划，没有手动编辑器或一排零", async () => {
  const create = vi.fn(),
    api = vi.fn().mockResolvedValue(wrap(empty));
  render(<Overview api={api} onCreate={create} token="" />);
  fireEvent.click(
    await screen.findByRole("button", { name: "创建第一个计划" }),
  );
  expect(create).toHaveBeenCalledOnce();
  expect(screen.queryByText("近 7 天成功发布")).not.toBeInTheDocument();
  expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
});
it("从全局记录读取历史快照，未打开时不请求详情", async () => {
  const record = {
    id: "t1",
    kind: "task",
    account_name: "甲",
    status: "succeeded",
    title: "旧版手动记录",
    at: "2026-04-02T01:00:00Z",
  };
  const url = "https://www.xiaohongshu.com/explore/test123";
  const api = vi.fn(async (path) =>
    path === "/overview?page=1"
      ? wrap({
          ...empty,
          published_last_7_days: 1,
          total: 1,
          records: [record],
        })
      : {
          account_id: "A",
          account_name: "甲",
          title: "旧版手动记录",
          content: "当时发布的完整正文",
          tags: ["记录"],
          result: { note_url: url },
        },
  );
  render(<Overview api={api} token="one" />);
  const button = await screen.findByRole("button", { name: /旧版手动记录/ });
  expect(api).toHaveBeenCalledTimes(1);
  fireEvent.click(button);
  const dialog = screen.getByRole("dialog", { name: "发布记录" });
  expect(await within(dialog).findByText("当时发布的完整正文")).toBeVisible();
  expect(within(dialog).queryByRole("textbox")).not.toBeInTheDocument();
  const header = within(dialog).getByRole("heading", { name: "发布记录" }).parentElement;
  const link = within(dialog).getByRole("link", { name: "打开笔记" });
  const copy = within(dialog).getByRole("button", { name: "复制链接" });
  expect(header).toContainElement(link);
  expect(header).toContainElement(copy);
  expect(link).toHaveAttribute("href", url);
  expect(link).toHaveAttribute("target", "_blank");
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  try {
    fireEvent.click(copy);
    expect(writeText).toHaveBeenCalledWith(url);
  } finally { vi.unstubAllGlobals(); }
  fireEvent.click(within(header).getByRole("button", { name: "关闭发布记录" }));
  expect(dialog).not.toBeInTheDocument();
  expect(api.mock.calls[1][0]).toBe("/overview/records/task/t1");
});
it("结果未知须明确核对且提交的是所见版本，不调用重试或发布接口", async () => {
  let reviewed = false;
  const item = {
    account_id: "A",
    account_name: "小甲",
    title: "待核对",
    revision: 5,
  };
  const api = vi.fn(async (path, opts) => {
    if (path.startsWith("/overview?"))
      return wrap({ ...empty, needs_review: reviewed ? [] : [item] });
    expect(path).toBe("/accounts/A/review-publication");
    expect(opts.body).toEqual({ confirmed: true, revision: 5 });
    reviewed = true;
    return {};
  });
  render(<Overview api={api} token="one" />);
  fireEvent.click(await screen.findByRole("button", { name: "核对结果" }));
  const btn = screen.getByRole("button", { name: "确认解除保护" });
  expect(btn).toBeDisabled();
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(btn);
  await waitFor(() =>
    expect(
      screen.queryByRole("button", { name: "核对结果" }),
    ).not.toBeInTheDocument(),
  );
  expect(reviewed).toBe(true);
});

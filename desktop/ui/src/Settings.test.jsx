import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import Settings from "./Settings.jsx";
import { useSettings } from "./useSettings.js";

function SettingsPage() {
  const config = useSettings();
  return <Settings config={config} />;
}

const ok = (data) => ({ ok: true, status: 200, json: async () => ({ success: true, data }) });
const saved = {
  initialized: true,
  text: { base_url: "https://text.invalid/v1", has_api_key: true, model: "original-text" },
  image: { base_url: "https://image.invalid/v1", has_api_key: true, model: "original-image" },
};
function setup(list) {
  const fetch = vi.fn(async (path, opts) => {
    if (path === "/api/v1/settings") return ok(saved);
    if (path === "/api/v1/ai/models") return list(JSON.parse(opts.body).kind);
    return { ok: false, status: 404, json: async () => ({ success: false }) };
  });
  vi.stubGlobal("fetch", fetch);
  render(<SettingsPage />);
  return fetch;
}

it.each(["text", "image"])("%s 读取成功主动展开全部模型；可选择、重新打开或手动填写", async (kind) => {
  const fetch = setup(() => ok({ models: ["first", "second", "second", " "] }));
  const field = await screen.findByDisplayValue(`original-${kind}`);
  const group = within(field.closest("fieldset"));
  fireEvent.click(group.getByRole("button", { name: "读取模型列表" }));
  const list = await screen.findByRole("listbox");
  expect(within(list).getAllByRole("option", { name: "second" })).toHaveLength(1);
  expect(field).toHaveValue(`original-${kind}`);
  const trigger = group.getByRole("combobox");
  expect(trigger).toHaveFocus();
  fireEvent.click(within(list).getByRole("option", { name: "first" }));
  expect(field).toHaveValue("first");
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  fireEvent.click(trigger);
  fireEvent.keyDown(trigger, { key: "End" });
  fireEvent.keyDown(trigger, { key: "Enter" });
  expect(field).toHaveValue("second");
  fireEvent.change(field, { target: { value: "custom" } });
  expect(screen.getByDisplayValue(kind === "text" ? "original-image" : "original-text")).toBeVisible();
  expect(fetch.mock.calls.some(([, opts]) => opts.method === "PUT")).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
  await waitFor(() => expect(JSON.parse(fetch.mock.calls.find(([, opts]) => opts.method === "PUT")[1].body)[kind].model).toBe("custom"));
});

it("刷新失败、空列表和换服务商不保留旧选项，也不覆盖已有模型名称", async () => {
  const list = vi.fn().mockResolvedValueOnce(ok({ models: ["previous"] }))
    .mockResolvedValueOnce({ ok: false, status: 502, json: async () => ({ error: "读取失败" }) })
    .mockResolvedValueOnce(ok({ models: [] })).mockResolvedValue(ok({ models: ["latest"] }));
  setup(list);
  const field = await screen.findByDisplayValue("original-text");
  const group = within(field.closest("fieldset"));
  const fetchModels = group.getByRole("button", { name: "读取模型列表" });
  fireEvent.click(fetchModels);
  await screen.findByRole("option", { name: "previous" });
  for (const n of [2, 3]) {
    fireEvent.click(fetchModels);
    await waitFor(() => expect(list).toHaveBeenCalledTimes(n));
    await waitFor(() => expect(fetchModels).toBeEnabled());
    expect(group.queryByRole("combobox")).not.toBeInTheDocument();
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
    expect(field).toHaveValue("original-text");
  }
  fireEvent.click(fetchModels);
  await screen.findByRole("option", { name: "latest" });
  fireEvent.change(group.getByLabelText("接口地址"), { target: { value: "https://other.invalid/v1" } });
  expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  expect(field).toHaveValue("original-text");
});

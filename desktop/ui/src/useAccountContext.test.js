import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useAccountContext } from "./useAccountContext.js";

const accounts = [{ id: "A", name: "甲" }, { id: "B", name: "乙" }];
const initial = { token: "service", active: true, busy: false };

describe("账号作用域", () => {
  it("切换账号取消旧身份检查和列表读取，即便请求迟到也不恢复旧选择", async () => {
    localStorage.setItem("hongshu-workbench.account.v1", "A");
    let finishList, finishStatus;
    const api = vi.fn()
      .mockResolvedValueOnce({ accounts })
      .mockImplementationOnce(() => new Promise((resolve) => { finishStatus = resolve; }))
      .mockImplementationOnce(() => new Promise((resolve) => { finishList = resolve; }));
    const { result } = renderHook(() => useAccountContext({ api, ...initial }));
    await waitFor(() => expect(result.current.manager.selectedId).toBe("A"));
    act(() => {
      result.current.account.checkStatus();
      result.current.manager.refresh();
    });
    const [[statusPath, status], [listPath, list]] = api.mock.calls.slice(1);
    expect(statusPath).toBe("/account/verify");
    expect(status).toMatchObject({ accountId: "A", token: "service" });
    expect(listPath).toBe("/accounts");
    act(() => result.current.manager.select("B"));
    expect(status.signal.aborted).toBe(true);
    expect(list.signal.aborted).toBe(true);
    await act(async () => {
      finishStatus({ account_id: "A", is_logged_in: true, status: "logged_in" });
      finishList({ accounts: [accounts[0]] });
    });
    expect(result.current.manager.selectedId).toBe("B");
    expect(result.current.manager.accounts).toEqual(accounts);
    expect(result.current.account.loggedIn).toBe(false);
  });

  it("销毁作用域时取消创建，迟到的创建结果不会选择账号或打开登录窗口", async () => {
    let finishCreate;
    const api = vi.fn().mockResolvedValueOnce({ accounts: [] })
      .mockImplementationOnce(() => new Promise((resolve) => { finishCreate = resolve; }));
    const { result, unmount } = renderHook(() => useAccountContext({ api, ...initial }));
    await waitFor(() => expect(result.current.manager.loading).toBe(false));
    let creation;
    act(() => { creation = result.current.manager.create("新账号"); });
    const [, options] = api.mock.calls[1];
    expect(options.method).toBe("POST");
    unmount();
    expect(options.signal.aborted).toBe(true);
    finishCreate({ account: accounts[0] });
    expect(await creation).toBe(false);
    expect(localStorage.getItem("hongshu-workbench.account.v1")).toBeNull();
    expect(api).toHaveBeenCalledTimes(2);
  });
});

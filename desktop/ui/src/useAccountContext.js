import { useEffect, useRef, useState } from "react";
import { canStartLogin, isVerificationRequired, useAccount } from "./accounts/useAccount.js";

const ACCOUNT_KEY = "hongshu-workbench.account.v1";

function savedAccount() {
  try {
    return localStorage.getItem(ACCOUNT_KEY) || "";
  } catch {
    return "";
  }
}

// 桌面壳按 token 重建；每次选择账号时都换用新的作用域对象。
export function useAccountContext({ api, token, active, busy }) {
  const [accounts, setAccounts] = useState([]);
  const [context, setContext] = useState(() => ({ accountId: null, token }));
  const scopeRef = useRef(context);
  const selectedId = context.accountId;
  const [activeLogin, setActiveLogin] = useState(null);
  const [listNotice, setListNotice] = useState({ message: "", type: "" });
  const [managing, setManaging] = useState("");
  const [loading, setLoading] = useState(true);
  const [loginAfterSelect, setLoginAfterSelect] = useState(null);
  const [preferredId] = useState(savedAccount);
  const listRequest = useRef(null);
  const initialList = useRef(true);
  const mutation = useRef(null);
  const selectedAccount = accounts.find((item) => item.id === selectedId);
  const account = useAccount({
    api,
    active,
    busy: busy || Boolean(managing),
    context,
    summary: selectedAccount,
    activeLogin,
    onStatus: (data, scope) => {
      if (scopeRef.current !== scope) return;
      const verificationRequired = isVerificationRequired(data);
      if (verificationRequired || data.is_logged_in || data.status === "not_logged_in") {
        setAccounts((items) =>
          items.map((item) =>
            item.id === scope.accountId
              ? {
                  ...item,
                  is_logged_in: verificationRequired
                    ? item.is_logged_in
                    : data.is_logged_in === true,
                  verification_required: verificationRequired,
                  nickname: data.username || item.nickname,
                  user_id: data.user_id || item.user_id,
                }
              : item,
          ),
        );
      }
      reloadAccounts({ silent: true });
    },
    onLoginSession: (session, id) =>
      setActiveLogin((previous) => {
        if (!session) return previous?.account_id === id ? null : previous;
        return previous?.account_id === session.account_id &&
          previous?.session_id === session.session_id
          ? previous
          : session;
      }),
  });

  function selectAccount(id, items = accounts) {
    if (id === scopeRef.current.accountId) return true;
    if (id && !items.some((item) => item.id === id)) return false;
    listRequest.current?.abort();
    listRequest.current = null;
    setLoading(false);
    account.invalidate();
    scopeRef.current = { accountId: id, token };
    setContext(scopeRef.current);
    if (id) {
      try {
        localStorage.setItem(ACCOUNT_KEY, id);
      } catch {
        /* 选择仍在本页生效。 */
      }
    }
    setListNotice({ message: "", type: "" });
    return true;
  }

  async function reloadAccounts({ silent = false } = {}) {
    listRequest.current?.abort();
    if (document.hidden) {
      listRequest.current = null;
      setLoading(false);
      return;
    }
    const controller = new AbortController();
    listRequest.current = controller;
    const initial = initialList.current;
    if (!silent || initial) setLoading(true);
    try {
      const data = await api("/accounts", { signal: controller.signal, token });
      if (listRequest.current !== controller || controller.signal.aborted) return;
      initialList.current = false;
      const items = Array.isArray(data?.accounts) ? data.accounts : [];
      setAccounts(items);
      setActiveLogin(data.active_login || null);
      if (initial) {
        const next = preferredId
          ? items.find((item) => item.id === preferredId)
          : items.length === 1
            ? items[0]
            : null;
        if (next) selectAccount(next.id, items);
        else if (preferredId)
          setListNotice({
            message: "上次选择的账号已不可用，请明确选择其他账号或添加账号。",
            type: "warning",
          });
        else setListNotice({ message: "", type: "" });
      } else if (
        scopeRef.current.accountId &&
        !items.some((item) => item.id === scopeRef.current.accountId)
      ) {
        if (selectAccount(null, items))
          setListNotice({
            message: "当前账号已被移除，请重新选择账号。",
            type: "warning",
          });
      }
    } catch (error) {
      if (
        listRequest.current === controller &&
        !controller.signal.aborted &&
        (!silent || initial)
      )
        setListNotice({ message: error.message, type: "error" });
    } finally {
      if (listRequest.current === controller) {
        listRequest.current = null;
        if (!controller.signal.aborted) setLoading(false);
      }
    }
  }

  useEffect(() => {
    reloadAccounts();
    return () => {
      listRequest.current?.abort();
      mutation.current?.abort();
    };
  }, [api, token]);

  useEffect(() => {
    let timer;
    const suspend = () => {
      window.clearInterval(timer);
      listRequest.current?.abort();
      listRequest.current = null;
      setLoading(false);
    };
    const resume = () => {
      window.clearInterval(timer);
      if (document.hidden) return;
      if (!mutation.current && !listRequest.current)
        reloadAccounts({ silent: true });
      if (active) {
        timer = window.setInterval(() => {
          if (!document.hidden && !mutation.current && !listRequest.current)
            reloadAccounts({ silent: true });
        }, 60000);
      }
    };
    const visibilityChanged = () => (document.hidden ? suspend() : resume());
    if (active && !document.hidden) resume();
    document.addEventListener("visibilitychange", visibilityChanged);
    window.addEventListener("pagehide", suspend);
    window.addEventListener("pageshow", resume);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", visibilityChanged);
      window.removeEventListener("pagehide", suspend);
      window.removeEventListener("pageshow", resume);
    };
  }, [active, api, token]);

  useEffect(() => {
    if (
      loginAfterSelect &&
      selectedId === loginAfterSelect &&
      !managing
    ) {
      setLoginAfterSelect(null);
      account.openLogin();
    }
  }, [loginAfterSelect, selectedId, managing]);

  async function manage(operation, action) {
    if (busy || mutation.current) return false;
    const request = new AbortController();
    mutation.current = request;
    listRequest.current?.abort();
    listRequest.current = null;
    setLoading(false);
    setManaging(operation);
    setListNotice({ message: "", type: "" });
    const scope = scopeRef.current;
    const managementAPI = async (path, options) => {
      const data = await api(path, { ...options, token, signal: request.signal });
      request.signal.throwIfAborted();
      if (scopeRef.current !== scope) throw new DOMException("账号已切换", "AbortError");
      return data;
    };
    try {
      await action(managementAPI);
      return true;
    } catch (error) {
      if (!request.signal.aborted && error.name !== "AbortError")
        setListNotice({ message: error.message, type: "error" });
      return false;
    } finally {
      if (!request.signal.aborted) setManaging("");
      mutation.current = null;
    }
  }

  const manager = {
    accounts,
    selectedId,
    selectedAccount,
    loading,
    managing,
    notice: listNotice,
    activeLogin,
    refresh: () => reloadAccounts(),
    select: (id) => {
      if (!mutation.current) selectAccount(id);
    },
    login: (id) => {
      const item = accounts.find((item) => item.id === id);
      const continuing =
        activeLogin?.account_id === id ||
        (selectedId === id &&
          account.browserSession &&
          (isVerificationRequired(item) || item?.is_logged_in !== true));
      if (
        !mutation.current &&
        item &&
        (continuing || canStartLogin(item)) &&
        selectAccount(id)
      )
        setLoginAfterSelect(id);
    },
    create: (name) =>
      manage("create", async (api) => {
        const data = await api("/accounts", { method: "POST", body: { name } });
        const items = [...accounts, data.account];
        setAccounts(items);
        if (selectAccount(data.account.id, items))
          setLoginAfterSelect(data.account.id);
        setListNotice({ message: "账号已添加，请完成扫码登录。", type: "" });
      }),
    rename: (id, name) =>
      manage("rename", async (api) => {
        const data = await api(`/accounts/${encodeURIComponent(id)}`, {
          method: "PATCH",
          body: { name },
        });
        setAccounts((items) =>
          items.map((item) => (item.id === id ? data.account : item)),
        );
        setListNotice({ message: "账号备注已更新。", type: "" });
      }),
    reset: (id) =>
      manage("reset", async (api) => {
        const data = await api(
          `/accounts/${encodeURIComponent(id)}/reset-profile`,
          { method: "POST" },
        );
        setAccounts((items) =>
          items.map((item) => (item.id === id ? data.account : item)),
        );
        if (id === selectedId) account.invalidate();
        await reloadAccounts({ silent: true });
        if (mutation.current?.signal.aborted) return;
        setListNotice({
          message: "浏览器数据已重置。账号身份已保留，请重新登录。",
          type: "",
        });
      }),
    remove: (id) =>
      manage("remove", async (api) => {
        await api(`/accounts/${encodeURIComponent(id)}`, { method: "DELETE" });
        if (id === selectedId) selectAccount(null);
        setAccounts((items) => items.filter((item) => item.id !== id));
        // 删除账号时一并清理旧版本遗留的本地数据。
        try {
          localStorage.removeItem(`hongshu-workbench.draft.v1:${id}`);
          localStorage.removeItem(`hongshu-workbench.publish.v1:${id}`);
        } catch {
          throw new Error(
            "账号已移除，但旧版本的本地数据未能清理，请在浏览器设置中清除此站点的数据。",
          );
        }
        setListNotice({
          message:
            "账号及其浏览器数据、下载文件和托管图片已移除。",
          type: "",
        });
      }),
  };
  return { manager, account };
}

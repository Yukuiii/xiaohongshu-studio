import { act, renderHook, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useSettings } from "./useSettings.js";

const ok = (data) => ({
  ok: true,
  status: 200,
  json: async () => ({ success: true, data }),
});
const deferred = () => {
  let resolve;
  const promise = new Promise((done) => {
    resolve = done;
  });
  return { promise, resolve };
};

function modelStore(initial = {}) {
  let initialized = initial.initialized ?? true;
  let stored = {
    text: { base_url: "", api_key: "", model: "", ...initial.text },
    image: { base_url: "", api_key: "", model: "", ...initial.image },
  };
  const publicSettings = () => ({
    initialized,
    ...Object.fromEntries(
      ["text", "image"].map((kind) => [
        kind,
        {
          base_url: stored[kind].base_url,
          model: stored[kind].model,
          has_api_key: Boolean(stored[kind].api_key),
        },
      ]),
    ),
  });
  return vi.fn(async (path, options) => {
    if (path === "/api/v1/settings") {
      if (options.method === "PUT") {
        const body = JSON.parse(options.body);
        if (body.only_if_uninitialized && initialized)
          return {
            ok: false,
            status: 409,
            json: async () => ({
              success: false,
              code: "SETTINGS_ALREADY_INITIALIZED",
              error: "配置已初始化",
            }),
          };
        for (const kind of ["text", "image"])
          stored[kind] = {
            ...body[kind],
            api_key: body[kind].api_key ?? stored[kind].api_key,
          };
        initialized = true;
      } else if (options.method === "DELETE") {
        stored = {
          text: { base_url: "", api_key: "", model: "" },
          image: { base_url: "", api_key: "", model: "" },
        };
        initialized = true;
      }
      return ok(publicSettings());
    }
    if (path === "/api/v1/ai/models") return ok({ models: ["stored-model"] });
    throw new Error(`未预期的请求：${path}`);
  });
}

describe("服务端模型配置", () => {
  const legacyKey = "hongshu-workbench.settings.v1";
  const tokenKey = "hongshu-workbench.token.v1";
  const configured = {
    base_url: "https://example.com/v1",
    api_key: "server-secret",
    model: "saved-model",
  };

  it("读取服务端配置时密钥输入框留空，并按模型类型读取列表", async () => {
    vi.stubGlobal("fetch", modelStore({ text: configured, image: configured }));
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsReady).toBe(true));
    expect(result.current.settings.text).toMatchObject({
      base_url: configured.base_url,
      model: configured.model,
      api_key: "",
      has_api_key: true,
    });
    expect(result.current.settingsForm.text.api_key).toBe("");
    await act(async () => {
      await result.current.readModels("image");
    });
    expect(result.current.models.image).toEqual(["stored-model"]);
    const request = fetch.mock.calls.find(
      ([path]) => path === "/api/v1/ai/models",
    );
    expect(JSON.parse(request[1].body)).toMatchObject({
      kind: "image",
      config: { api_key: "" },
    });
    expect(JSON.stringify(localStorage)).not.toContain("server-secret");
  });

  it("初始化期间更改接口地址会清除旧浏览器密钥，读取模型不能转发旧密钥", async () => {
    const late = deferred();
    const original = modelStore();
    let pending = true;
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) => {
        if (
          path === "/api/v1/settings" &&
          options.method === "GET" &&
          pending
        ) {
          pending = false;
          return late.promise;
        }
        return original(path, options);
      }),
    );
    localStorage.setItem(legacyKey, JSON.stringify({ text: configured }));
    const { result } = renderHook(useSettings);
    act(() => {
      result.current.changeSetting(
        "text",
        "base_url",
        "https://other.example/v1",
      );
    });
    expect(result.current.settingsForm.text.api_key).toBe("");
    await act(async () => {
      await result.current.readModels("text");
    });
    expect(
      fetch.mock.calls.some(([path]) => path === "/api/v1/ai/models"),
    ).toBe(false);
    await act(async () => {
      late.resolve(ok({ initialized: true, text: {}, image: {} }));
    });
    expect(result.current.settingsReady).toBe(true);
    expect(result.current.settingsForm.text.api_key).toBe("");
    await act(async () => {
      await result.current.readModels("text");
    });
    expect(
      fetch.mock.calls.some(([path]) => path === "/api/v1/ai/models"),
    ).toBe(false);
    expect(JSON.stringify(fetch.mock.calls)).not.toContain(configured.api_key);
  });

  it("初始化时只编辑文字模型，读取和保存均保留未编辑的生图配置", async () => {
    const late = deferred();
    const original = modelStore({ image: configured });
    let pending = true;
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) => {
        if (
          path === "/api/v1/settings" &&
          options.method === "GET" &&
          pending
        ) {
          pending = false;
          return late.promise;
        }
        return original(path, options);
      }),
    );
    const { result } = renderHook(useSettings);
    act(() => {
      result.current.changeSetting(
        "text",
        "base_url",
        "https://text.example/v1",
      );
      result.current.changeSetting("text", "api_key", "new-text-key");
      result.current.changeSetting("text", "model", "new-text-model");
    });
    await act(async () => {
      late.resolve(
        ok({
          initialized: true,
          text: {},
          image: {
            base_url: configured.base_url,
            model: configured.model,
            has_api_key: true,
          },
        }),
      );
    });
    expect(result.current.settingsForm.image.base_url).toBe(
      configured.base_url,
    );
    expect(result.current.settingsForm.image.model).toBe(configured.model);
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    const saved = fetch.mock.calls.find(
      ([, options]) => options.method === "PUT",
    );
    expect(JSON.parse(saved[1].body).image).toEqual({
      base_url: configured.base_url,
      model: configured.model,
    });
    expect(result.current.settings.image.has_api_key).toBe(true);
    expect(result.current.settings.image.model).toBe(configured.model);
  });

  it("旧浏览器配置只迁入未初始化的服务端，新浏览器可从服务端重新读取", async () => {
    const api = modelStore({ initialized: false });
    vi.stubGlobal("fetch", api);
    localStorage.setItem(
      legacyKey,
      JSON.stringify({
        text: configured,
        image: { base_url: "", api_key: "", model: "" },
        token: "workbench-token",
      }),
    );
    const first = renderHook(useSettings);
    await waitFor(() => expect(first.result.current.settingsReady).toBe(true));
    const saves = api.mock.calls.filter(
      ([path, options]) =>
        path === "/api/v1/settings" && options.method === "PUT",
    );
    expect(saves).toHaveLength(1);
    expect(JSON.parse(saves[0][1].body)).toMatchObject({
      only_if_uninitialized: true,
      text: configured,
    });
    expect(localStorage.getItem(legacyKey)).toBeNull();
    expect(localStorage.getItem(tokenKey)).toBe("workbench-token");
    expect(first.result.current.settings.text.api_key).toBe("");
    first.unmount();
    localStorage.clear();
    const second = renderHook(useSettings);
    await waitFor(() => expect(second.result.current.settingsReady).toBe(true));
    expect(second.result.current.settings.text.model).toBe(configured.model);
    expect(second.result.current.settings.text.has_api_key).toBe(true);
    expect(
      api.mock.calls.filter(([, options]) => options.method === "PUT"),
    ).toHaveLength(1);
  });

  it("服务端已有配置时忽略旧浏览器的模型值，清理旧密钥缓存", async () => {
    vi.stubGlobal("fetch", modelStore({ text: configured }));
    localStorage.setItem(
      legacyKey,
      JSON.stringify({
        text: { ...configured, api_key: "old-browser-key", model: "old-model" },
        token: "service-token",
      }),
    );
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsReady).toBe(true));
    expect(result.current.settings.text.model).toBe("saved-model");
    expect(
      fetch.mock.calls.some(([, options]) => options.method === "PUT"),
    ).toBe(false);
    expect(localStorage.getItem(legacyKey)).toBeNull();
    expect(localStorage.getItem(tokenKey)).toBe("service-token");
  });

  it("迁移失败保留旧密钥与表单，重试保存成功后才删除旧缓存", async () => {
    const original = modelStore({ initialized: false });
    let fail = true;
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) => {
        if (path === "/api/v1/settings" && options.method === "PUT" && fail)
          return Promise.resolve({
            ok: false,
            status: 500,
            json: async () => ({ success: false, error: "配置文件暂时不可写" }),
          });
        return original(path, options);
      }),
    );
    const legacy = JSON.stringify({ text: configured });
    localStorage.setItem(legacyKey, legacy);
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsLoading).toBe(false));
    expect(result.current.settingsReady).toBe(false);
    expect(result.current.settingsForm.text.api_key).toBe("server-secret");
    expect(localStorage.getItem(legacyKey)).toBe(legacy);
    fail = false;
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    expect(result.current.settingsReady).toBe(true);
    expect(result.current.settings.text.has_api_key).toBe(true);
    expect(localStorage.getItem(legacyKey)).toBeNull();
  });

  it("修改模型时保留服务端密钥，替换密钥后再次清空密码输入框", async () => {
    vi.stubGlobal("fetch", modelStore({ text: configured }));
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsReady).toBe(true));
    act(() => {
      result.current.changeSetting("text", "model", "new-model");
    });
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    let writes = fetch.mock.calls.filter(
      ([, options]) => options.method === "PUT",
    );
    expect(JSON.parse(writes[0][1].body).text).not.toHaveProperty("api_key");
    act(() => {
      result.current.changeSetting("text", "api_key", " replacement-secret ");
    });
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    writes = fetch.mock.calls.filter(([, options]) => options.method === "PUT");
    expect(JSON.parse(writes[1][1].body).text.api_key).toBe(
      "replacement-secret",
    );
    expect(result.current.settingsForm.text.api_key).toBe("");
    expect(result.current.settings.text.has_api_key).toBe(true);
    expect(JSON.stringify(localStorage)).not.toContain("replacement-secret");
  });

  it("清空服务器模型时保留令牌，旧浏览器配置不能复活", async () => {
    const api = modelStore({ text: configured });
    vi.stubGlobal("fetch", api);
    localStorage.setItem(tokenKey, "service-token");
    const first = renderHook(useSettings);
    await waitFor(() => expect(first.result.current.settingsReady).toBe(true));
    await act(async () => {
      expect(await first.result.current.clearSettings()).toBe(true);
    });
    expect(localStorage.getItem(tokenKey)).toBe("service-token");
    first.unmount();
    localStorage.setItem(legacyKey, JSON.stringify({ text: configured }));
    const second = renderHook(useSettings);
    await waitFor(() => expect(second.result.current.settingsReady).toBe(true));
    expect(second.result.current.settings.text).toMatchObject({
      base_url: "",
      api_key: "",
      model: "",
      has_api_key: false,
    });
    expect(api.mock.calls.some(([, options]) => options.method === "PUT")).toBe(
      false,
    );
  });

  it("补充工作台令牌后先读取服务器配置，不用空表单覆盖已有模型", async () => {
    const original = modelStore({ text: configured });
    localStorage.setItem(tokenKey, "wrong-token");
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) => {
        if (
          path === "/api/v1/settings" &&
          options.headers.Authorization !== "Bearer correct-token"
        )
          return Promise.resolve({
            ok: false,
            status: 401,
            json: async () => ({ success: false }),
          });
        return original(path, options);
      }),
    );
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsLoading).toBe(false));
    act(() => {
      result.current.changeSetting("token", null, "correct-token");
    });
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    expect(result.current.settings.text.model).toBe(configured.model);
    expect(result.current.settings.text.has_api_key).toBe(true);
    expect(localStorage.getItem(tokenKey)).toBe("correct-token");
    expect(
      fetch.mock.calls.some(([, options]) => options.method === "PUT"),
    ).toBe(false);
  });

  it("只保存访问令牌不初始化空模型配置，仍允许旧浏览器随后迁移", async () => {
    const api = modelStore({ initialized: false });
    vi.stubGlobal("fetch", api);
    const first = renderHook(useSettings);
    await waitFor(() => expect(first.result.current.settingsReady).toBe(true));
    act(() => {
      first.result.current.changeSetting("token", null, "service-token");
    });
    await act(async () => {
      expect(await first.result.current.saveSettings()).toBe(true);
    });
    expect(api.mock.calls.some(([, options]) => options.method === "PUT")).toBe(
      false,
    );
    expect(localStorage.getItem(tokenKey)).toBe("service-token");
    first.unmount();
    localStorage.setItem(legacyKey, JSON.stringify({ text: configured }));
    const second = renderHook(useSettings);
    await waitFor(() => expect(second.result.current.settingsReady).toBe(true));
    expect(second.result.current.settings.text.model).toBe(configured.model);
    expect(
      api.mock.calls.filter(([, options]) => options.method === "PUT"),
    ).toHaveLength(1);
  });

  it("旧令牌的迟到配置不能覆盖新令牌读取的模型", async () => {
    const late = deferred();
    const original = modelStore({ text: configured });
    localStorage.setItem(tokenKey, "old-token");
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) =>
        path === "/api/v1/settings" &&
        options.headers.Authorization === "Bearer old-token"
          ? late.promise
          : original(path, options),
      ),
    );
    const { result } = renderHook(useSettings);
    act(() => {
      result.current.changeSetting("token", null, "new-token");
    });
    await act(async () => {
      expect(await result.current.saveSettings()).toBe(true);
    });
    await act(async () => {
      late.resolve(
        ok({
          initialized: true,
          text: { ...configured, model: "stale-model" },
          image: {},
        }),
      );
    });
    expect(result.current.settings.token).toBe("new-token");
    expect(result.current.settings.text.model).toBe(configured.model);
    expect(localStorage.getItem(tokenKey)).toBe("new-token");
  });

  it("迁移并发冲突后读取已有配置，不覆盖另一浏览器的设置", async () => {
    const original = modelStore({ text: configured });
    let firstRead = true;
    vi.stubGlobal(
      "fetch",
      vi.fn((path, options) => {
        if (
          path === "/api/v1/settings" &&
          options.method === "GET" &&
          firstRead
        ) {
          firstRead = false;
          return Promise.resolve(
            ok({ initialized: false, text: {}, image: {} }),
          );
        }
        return original(path, options);
      }),
    );
    localStorage.setItem(
      legacyKey,
      JSON.stringify({ text: { ...configured, model: "losing-model" } }),
    );
    const { result } = renderHook(useSettings);
    await waitFor(() => expect(result.current.settingsReady).toBe(true));
    expect(result.current.settings.text.model).toBe(configured.model);
    expect(localStorage.getItem(legacyKey)).toBeNull();
  });
});

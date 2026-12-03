import { useCallback, useEffect, useRef, useState } from "react";
import { createAPI, redact } from "./api.js";

const SETTINGS_KEY = "hongshu-workbench.settings.v1";
const TOKEN_KEY = "hongshu-workbench.token.v1";
const emptySettings = (token = "") => ({
  text: { base_url: "", api_key: "", model: "", has_api_key: false },
  image: { base_url: "", api_key: "", model: "", has_api_key: false },
  token,
});
const emptyNotice = () => ({ message: "", type: "" });

function safeConfig(value) {
  return {
    ...Object.fromEntries(
      ["base_url", "api_key", "model"].map((key) => [
        key,
        typeof value?.[key] === "string" ? value[key] : "",
      ]),
    ),
    has_api_key: value?.has_api_key === true,
  };
}

function trimmedConfig(value) {
  const config = safeConfig(value);
  return {
    ...config,
    base_url: config.base_url.trim(),
    api_key: config.api_key.trim(),
    model: config.model.trim(),
  };
}

function serverSettings(data, token) {
  if (typeof data?.initialized !== "boolean")
    throw new Error("服务端模型配置响应无效，请检查服务版本。");
  return {
    text: safeConfig({ ...data.text, api_key: "" }),
    image: safeConfig({ ...data.image, api_key: "" }),
    token,
  };
}

function settingsBody(settings) {
  return Object.fromEntries(
    ["text", "image"].map((kind) => {
      const config = trimmedConfig(settings[kind]);
      return [
        kind,
        {
          base_url: config.base_url,
          model: config.model,
          ...(!config.has_api_key ||
          config.api_key ||
          (!config.base_url && !config.model)
            ? { api_key: config.api_key }
            : {}),
        },
      ];
    }),
  );
}

function initialState() {
  let available = true;
  function load(key) {
    try {
      const value = localStorage.getItem(key);
      return value ? JSON.parse(value) : null;
    } catch {
      available = false;
      return null;
    }
  }
  const savedSettings = load(SETTINGS_KEY);
  let token =
    typeof savedSettings?.token === "string" ? savedSettings.token : "";
  try {
    token = localStorage.getItem(TOKEN_KEY) ?? token;
  } catch {
    available = false;
  }
  const settings = emptySettings(token);
  const settingsForm = {
    text: safeConfig(savedSettings?.text),
    image: safeConfig(savedSettings?.image),
    token,
  };
  return {
    settings,
    settingsForm,
    settingsLoading: true,
    settingsReady: false,
    busy: false,
    operation: "",
    settingsStatus: emptyNotice(),
    persistenceAvailable: available,
    models: { text: [], image: [] },
  };
}

function validateConfig(config, name, requireModel = true) {
  let url;
  try {
    url = new URL(config.base_url);
  } catch {
    throw new Error(`请在左侧「设置」中填写${name}的完整接口地址。`);
  }
  if (
    !["http:", "https:"].includes(url.protocol) ||
    url.username ||
    url.password
  )
    throw new Error(
      `${name}接口地址须为 HTTP 或 HTTPS 地址，且不能包含登录凭证。`,
    );
  if (
    url.search ||
    url.hash ||
    config.base_url.includes("?") ||
    config.base_url.includes("#")
  )
    throw new Error(
      `${name}接口地址不能包含查询参数或片段，请填写基础接口地址。`,
    );
  if (!config.api_key.trim() && !config.has_api_key)
    throw new Error(`请在左侧「设置」中填写${name}的 API Key。`);
  if (requireModel && !config.model)
    throw new Error(`请在左侧「设置」中填写${name}的模型名称。`);
}

export function useSettings() {
  const [state, setState] = useState(initialState);
  const current = useRef(state);
  const settingsRequest = useRef(null);
  const loadedSettingsToken = useRef(null);
  const legacySettings = useRef(state.settingsForm);
  const settingsDirty = useRef({ text: false, image: false });
  const modelRequest = useRef(null);
  useEffect(() => () => {
    modelRequest.current?.abort();
    settingsRequest.current?.abort();
    settingsRequest.current = null;
  }, []);
  const update = useCallback((patch) => {
    const changes =
      typeof patch === "function" ? patch(current.current) : patch;
    current.current = { ...current.current, ...changes };
    setState(current.current);
  }, []);
  const [api] = useState(() =>
    createAPI(
      () => current.current.settings,
      () => current.current.settingsForm,
    ),
  );
  const fetchModelSettings = useCallback(
    async (token, signal, migrate = true) => {
      let data = await api("/settings", { token, signal });
      signal.throwIfAborted();
      serverSettings(data, token);
      const legacy = legacySettings.current;
      const hasLegacy =
        legacy &&
        ["text", "image"].some((kind) =>
          ["base_url", "api_key", "model"].some((key) => legacy[kind][key]),
        );
      if (migrate && !data.initialized && hasLegacy) {
        try {
          data = await api("/settings", {
            method: "PUT",
            token,
            signal,
            body: {
              ...settingsBody(legacy),
              only_if_uninitialized: true,
            },
          });
        } catch (error) {
          if (error.code !== "SETTINGS_ALREADY_INITIALIZED") throw error;
          data = await api("/settings", { token, signal });
        }
        signal.throwIfAborted();
      }
      return data;
    },
    [api],
  );
  const errorMessage = (error) =>
    redact(
      error.message,
      current.current.settings,
      current.current.settingsForm,
    );
  const notice = (message, type = "") => update({ settingsStatus: { message, type } });
  const storageFailure = useCallback(() => update({ persistenceAvailable: false }), [update]);

  const applyModelSettings = useCallback(
    (data, token, preserveEdits = false) => {
      const settings = serverSettings(data, token);
      const settingsForm = structuredClone(settings);
      if (preserveEdits) {
        settingsForm.token = current.current.settingsForm.token;
        for (const kind of ["text", "image"])
          if (settingsDirty.current[kind])
            settingsForm[kind] = {
              ...current.current.settingsForm[kind],
              has_api_key: settings[kind].has_api_key,
            };
      }
      loadedSettingsToken.current = token;
      legacySettings.current = null;
      update({
        settings,
        settingsForm,
        settingsReady: true,
        settingsLoading: false,
        ...(current.current.settings.token !== token ? { models: { text: [], image: [] } } : {}),
      });
      if (!preserveEdits) settingsDirty.current = { text: false, image: false };
      try {
        localStorage.removeItem(SETTINGS_KEY);
        localStorage.setItem(TOKEN_KEY, token);
        return true;
      } catch {
        storageFailure();
        return false;
      }
    },
    [storageFailure, update],
  );

  useEffect(() => {
    const token = state.settings.token;
    if (loadedSettingsToken.current === token && current.current.settingsReady)
      return;
    const controller = new AbortController();
    settingsRequest.current?.abort();
    settingsRequest.current = controller;
    update({ settingsLoading: true, settingsReady: false });
    (async () => {
      try {
        const data = await fetchModelSettings(token, controller.signal);
        if (settingsRequest.current !== controller || controller.signal.aborted)
          return;
        const localSaved = applyModelSettings(data, token, true);
        update({
          settingsStatus: localSaved
            ? emptyNotice()
            : {
                message: "模型配置已从服务端读取，但浏览器本地凭证未能更新。",
                type: "warning",
              },
        });
      } catch (error) {
        if (settingsRequest.current !== controller || controller.signal.aborted)
          return;
        update({
          settingsLoading: false,
          settingsReady: false,
          settingsStatus: {
            message: redact(
              error.message,
              current.current.settings,
              current.current.settingsForm,
            ),
            type: "error",
          },
        });
      } finally {
        if (settingsRequest.current === controller)
          settingsRequest.current = null;
      }
    })();
    return () => {
      controller.abort();
      if (settingsRequest.current === controller)
        settingsRequest.current = null;
    };
  }, [
    api,
    state.settings.token,
    update,
    fetchModelSettings,
    applyModelSettings,
  ]);

  function changeSetting(kind, key, value) {
    if (current.current.busy) return;
    if (kind !== "token") settingsDirty.current[kind] = true;
    update(({ settingsForm, models }) => {
      if (kind === "token") {
        return { settingsForm: { ...settingsForm, token: value }, models: { text: [], image: [] } };
      }
      const changed = settingsForm[kind][key] !== value;
      const providerChanged = changed && (key === "base_url" || key === "api_key");
      return {
        settingsForm: {
          ...settingsForm,
          [kind]: {
            ...settingsForm[kind],
            [key]: value,
            ...(changed && key === "base_url" ? { api_key: "" } : {}),
          },
        },
        ...(providerChanged ? { models: { ...models, [kind]: [] } } : {}),
      };
    });
  }

  async function saveSettings() {
    if (current.current.busy) return false;
    const controller = new AbortController();
    settingsRequest.current?.abort();
    settingsRequest.current = controller;
    const dirtyKinds = { ...settingsDirty.current };
    const dirty = dirtyKinds.text || dirtyKinds.image;
    const form = current.current.settingsForm;
    const next = {
      text: trimmedConfig(form.text),
      image: trimmedConfig(form.image),
      token: form.token.trim(),
    };
    update({ busy: true, operation: "save-settings", settingsLoading: true });
    let saved = false;
    try {
      let data = await fetchModelSettings(
        next.token,
        controller.signal,
        !dirty,
      );
      const stored = serverSettings(data, next.token);
      for (const kind of ["text", "image"]) {
        if (data.initialized && !dirtyKinds[kind]) next[kind] = stored[kind];
        else next[kind].has_api_key = stored[kind].has_api_key;
      }
      for (const kind of ["text", "image"])
        if (["base_url", "api_key", "model"].some((key) => next[kind][key]))
          validateConfig(next[kind], kind === "text" ? "文字模型" : "生图模型");
      if (dirty)
        data = await api("/settings", {
          method: "PUT",
          token: next.token,
          signal: controller.signal,
          body: settingsBody(next),
        });
      controller.signal.throwIfAborted();
      if (settingsRequest.current !== controller) return false;
      const localSaved = applyModelSettings(data, next.token);
      notice(
        localSaved
          ? data.initialized
            ? "模型配置已保存到服务端，重启应用后可继续使用。"
            : "访问令牌已保存，模型配置尚未设置。"
          : "服务端模型设置已应用，但浏览器本地凭证未能更新。",
        localSaved ? "" : "warning",
      );
      saved = true;
    } catch (error) {
      if (settingsRequest.current === controller && !controller.signal.aborted)
        notice(errorMessage(error), "error");
    } finally {
      if (settingsRequest.current === controller) {
        settingsRequest.current = null;
        update({ busy: false, operation: "", settingsLoading: false });
      }
    }
    return saved;
  }

  async function clearSettings() {
    if (current.current.busy) return false;
    const controller = new AbortController();
    settingsRequest.current?.abort();
    settingsRequest.current = controller;
    update({ busy: true, operation: "clear-settings", settingsLoading: true });
    try {
      const token = current.current.settings.token;
      const data = await api("/settings", {
        method: "DELETE",
        token,
        signal: controller.signal,
      });
      controller.signal.throwIfAborted();
      if (settingsRequest.current !== controller) return false;
      applyModelSettings(data, token);
      update({ models: { text: [], image: [] } });
      notice("已清空服务端模型配置，账号和服务访问令牌已保留。");
      return true;
    } catch (error) {
      if (settingsRequest.current === controller && !controller.signal.aborted)
        notice(errorMessage(error), "error");
      return false;
    } finally {
      if (settingsRequest.current === controller) {
        settingsRequest.current = null;
        update({ busy: false, operation: "", settingsLoading: false });
      }
    }
  }

  async function readModels(kind) {
    if (current.current.busy) return;
    const controller = new AbortController();
    modelRequest.current = controller;
    update((value) => ({ busy: true, operation: `${kind}-models`, settingsStatus: emptyNotice(), models: { ...value.models, [kind]: [] } }));
    try {
      const config = trimmedConfig(current.current.settingsForm[kind]);
      validateConfig(
        config,
        kind === "text" ? "文字模型" : "生图模型",
        false,
      );
      const data = await api("/ai/models", {
        method: "POST",
        signal: controller.signal,
        body: { kind, config },
        token: current.current.settingsForm.token.trim(),
      });
      controller.signal.throwIfAborted();
      const models = Array.isArray(data?.models)
        ? [...new Set(data.models.filter((model) => typeof model === "string" && model.trim()))]
        : [];
      update((value) => ({ models: { ...value.models, [kind]: models } }));
      notice(
        models.length
          ? `已读取 ${models.length} 个模型，可从列表选择或手动填写。`
          : "接口未返回模型列表，请手动填写模型名称。",
        models.length ? "" : "warning",
      );
      return models.length > 0;
    } catch (error) {
      if (!controller.signal.aborted) notice(errorMessage(error), "error");
    } finally {
      if (!controller.signal.aborted) update({ busy: false, operation: "" });
      modelRequest.current = null;
    }
  }

  return { ...state, api, changeSetting, saveSettings, clearSettings, readModels };
}

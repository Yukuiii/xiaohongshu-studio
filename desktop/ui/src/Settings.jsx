import { useEffect, useState } from "react";
import { Dialog } from "./components.jsx";
import Select from "./Select.jsx";
import DesktopUpdate from "./DesktopUpdate.jsx";
import { ToastNotice } from "./notifications.jsx";

export default function Settings({ config, active = true }) {
  const [confirmClear, setConfirmClear] = useState(false);
  const [menuRequest, setMenuRequest] = useState(null);
  useEffect(() => {
    if (!active) {
      setConfirmClear(false);
      setMenuRequest(null);
    }
  }, [active]);
  async function loadModels(kind) {
    if (await config.readModels(kind)) {
      setMenuRequest((previous) => ({ kind, sequence: (previous?.sequence ?? 0) + 1 }));
    }
  }
  return (
    <>
      <header className="intro">
        <div>
          <p className="eyebrow">让创作工具，配合你的习惯</p>
          <h1 id="settings-title" tabIndex={-1}>
            设置
          </h1>
          <p className="muted">连接模型服务，管理工作台共用的模型配置。</p>
        </div>
      </header>
      {active && (
        <DesktopUpdate
          key={config.settings.token}
          api={config.api}
          token={config.settings.token}
          busy={config.busy}
        />
      )}
      <form
        id="settings-form"
        className="card settings-form"
        onSubmit={(event) => {
          event.preventDefault();
          config.saveSettings();
        }}
      >
        <div className="section-heading">
          <h2>模型与访问设置</h2>
        </div>
        <p className="muted settings-description">
          模型配置保存在本机应用数据库，所有账号共用，重启或升级后继续保留。
          已保存的 API Key 不会返回界面。
        </p>
        {["text", "image"].map((kind) => (
          <fieldset key={kind} disabled={config.busy || config.settingsLoading}>
            <legend>
              {kind === "text" ? (
                <>
                  文字模型 <span className="required">*</span>
                </>
              ) : (
                <>
                  生图模型 <span className="field-note">选填 · 独立配置</span>
                </>
              )}
            </legend>
            <label htmlFor={`${kind}-url`}>接口地址</label>
            <input
              type="url"
              id={`${kind}-url`}
              value={config.settingsForm[kind].base_url}
              onChange={(event) =>
                config.changeSetting(kind, "base_url", event.target.value)
              }
              placeholder={
                kind === "text"
                  ? "https://api.openai.com/v1"
                  : "支持 Responses 生图工具的接口地址"
              }
              disabled={config.busy}
            />
            <p className="helper">{kind === "text"
              ? "试写和定时写稿只使用流式 Responses API。可填写基础地址或完整的 /responses 端点。"
              : "图文配图通过流式 Responses 的 image_generation 工具生成。可与文字模型使用同一渠道，长文不调用此配置。"}</p>
            <label htmlFor={`${kind}-key`}>API Key</label>
            <input
              type="password"
              id={`${kind}-key`}
              autoComplete="off"
              value={config.settingsForm[kind].api_key}
              onChange={(event) =>
                config.changeSetting(kind, "api_key", event.target.value)
              }
              placeholder={
                config.settingsForm[kind].has_api_key
                  ? "服务端已保存，留空保留原密钥"
                  : `填写${kind === "text" ? "文字" : "生图"}模型的密钥`
              }
              disabled={config.busy}
            />
            {config.settingsForm[kind].has_api_key && (
              <p className="helper">
                同一接口可沿用已保存的密钥；更换接口地址时请填写新的 API Key。
              </p>
            )}
            <label htmlFor={`${kind}-model`}>模型名称</label>
            <div className="input-action">
              <input
                id={`${kind}-model`}
                value={config.settingsForm[kind].model}
                onChange={(event) =>
                  config.changeSetting(kind, "model", event.target.value)
                }
                placeholder="填写模型名称，或读取列表选择"
                disabled={config.busy}
              />
              <button
                type="button"
                id={`${kind}-models-button`}
                className="button small"
                onClick={() => loadModels(kind)}
                disabled={config.busy}
              >
                {config.operation === `${kind}-models`
                  ? "正在读取…"
                  : "读取模型列表"}
              </button>
            </div>
            {active && config.models[kind].length > 0 && <>
              <label htmlFor={`${kind}-choices`}>可用{kind === "text" ? "文字" : "生图"}模型（{config.models[kind].length}）</label>
              <Select id={`${kind}-choices`}
                value={config.models[kind].includes(config.settingsForm[kind].model) ? config.settingsForm[kind].model : ""}
                disabled={config.busy || config.settingsLoading}
                openRequest={menuRequest?.kind === kind ? menuRequest.sequence : 0}
                onChange={(event) => config.changeSetting(kind, "model", event.target.value)}>
                <option value="" disabled>从列表选择模型</option>
                {config.models[kind].map((model) => <option key={model} value={model}>{model}</option>)}
              </Select>
            </>}
          </fieldset>
        ))}
        <details className="advanced">
          <summary>高级：服务访问令牌</summary>
          <label htmlFor="service-token">工作台访问令牌</label>
          <input
            type="password"
            id="service-token"
            autoComplete="off"
            value={config.settingsForm.token}
            onChange={(event) =>
              config.changeSetting("token", "", event.target.value)
            }
            placeholder="仅在服务启用访问保护时填写"
            disabled={config.busy}
          />
          <p className="helper">
            这是工作台服务的访问凭证，与模型 API Key 不同。
          </p>
        </details>
        <ToastNotice notice={config.settingsStatus} />
        <div className="dialog-actions">
          <button
            type="button"
            id="clear-settings"
            className="button quiet"
            onClick={() => setConfirmClear(true)}
            disabled={config.busy || config.settingsLoading || !config.settingsReady}
          >
            清空模型配置
          </button>
          <button type="submit" className="button primary" disabled={config.busy}>
            保存设置
          </button>
        </div>
      </form>
      <Dialog
        open={active && confirmClear}
        onClose={() => setConfirmClear(false)}
        busy={config.busy}
        id="clear-model-settings"
        title="清空服务端模型配置？"
      >
        <p className="muted">
          将删除文字和生图模型的地址、名称及 API
          Key，所有使用此工作台的浏览器都会受到影响。账号和本浏览器的服务访问令牌会保留。
        </p>
        <div className="dialog-actions">
          <button
            type="button"
            className="button"
            disabled={config.busy}
            onClick={() => setConfirmClear(false)}
          >
            取消
          </button>
          <button
            type="button"
            className="button primary"
            disabled={config.busy}
            onClick={async () => {
              if (await config.clearSettings()) setConfirmClear(false);
            }}
          >
            确认清空
          </button>
        </div>
      </Dialog>
    </>
  );
}

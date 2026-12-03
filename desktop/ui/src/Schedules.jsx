import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { Dialog, PublishedNoteLink } from "./components.jsx";
import { ToastNotice } from "./notifications.jsx";
import { useSchedules } from "./useSchedules.js";
import NotePreview from "./NotePreview.jsx";
import Select from "./Select.jsx";
import "./schedules.css";

const trialProgress = { type: "busy", message: "正在试写…" };
const weekdays = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];
const statuses = { running: "执行中", publishing: "发布中", succeeded: "发布成功", failed: "执行失败", uncertain: "发布结果未知", skipped: "已跳过" };
const stages = { searching: "准备创作", reading: "准备创作", composing: "撰写笔记", imaging: "生成配图", publishing: "发布笔记", finished: "已结束" };
const publicationLabel = (type) => type === "long_text" ? "长文" : "图文";
const canRetry = (schedule) => schedule.retry_allowed === true && Boolean(schedule.last_run_id) &&
  ["failed", "skipped"].includes(schedule.last_run_status) && !schedule.active_run_id;
const detailDrawerQuery = "(width < 960px)";
const getDetailDrawer = () => window.matchMedia?.(detailDrawerQuery).matches ?? false;
const subscribeDetailDrawer = (onChange) => {
  const media = window.matchMedia?.(detailDrawerQuery);
  media?.addEventListener("change", onChange);
  return () => media?.removeEventListener("change", onChange);
};
const time = (value) => {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : date.toLocaleString("zh-CN", { hour12: false });
};
const imageCounts = Array.from({ length: 9 }, (_, index) => index + 1);
const savedCount = (count) => imageCounts.includes(count) ? count : 1;
function computerTimezone() {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || ""; }
  catch { return ""; }
}

const intervalPresets = {
  hourly: { label: "每小时", cron: "0 * * * *", hint: "每小时整点执行。" },
  tenMinutes: { label: "每 10 分钟", cron: "*/10 * * * *", hint: "每小时的 00、10、20、30、40、50 分执行。" },
};

function cadence(cron = "0 9 * * *") {
  const fields = cron.trim().split(/\s+/);
  const [minute, hour, day, month, weekday] = fields;
  const result = { mode: "custom", time: "09:00", weekday: "1", day: "1", cron };
  const normalized = fields.join(" ");
  for (const [mode, preset] of Object.entries(intervalPresets)) {
    if (normalized === preset.cron) return { ...result, mode };
  }
  if (fields.length !== 5 || !/^\d+$/.test(minute) || +minute > 59 || !/^\d+$/.test(hour) || +hour > 23 || month !== "*") return result;
  result.time = `${hour.padStart(2, "0")}:${minute.padStart(2, "0")}`;
  if (day === "*" && weekday === "*") result.mode = "daily";
  else if (day === "*" && /^[0-7]$/.test(weekday)) {
    result.mode = "weekly";
    result.weekday = String(+weekday % 7);
  } else if (weekday === "*" && /^\d+$/.test(day) && +day >= 1 && +day <= 31) {
    result.mode = "monthly";
    result.day = String(+day);
  }
  return result;
}
function cronFor(form) {
  if (intervalPresets[form.mode]) return intervalPresets[form.mode].cron;
  if (form.mode === "custom") return form.cron.trim();
  if (!form.time || (form.mode === "monthly" && !form.day)) return "";
  const [hour, minute] = form.time.split(":").map(Number);
  return `${minute} ${hour} ${form.mode === "monthly" ? form.day : "*"} * ${form.mode === "weekly" ? form.weekday : "*"}`;
}
function ruleLabel(cron) {
  const rule = cadence(cron);
  if (intervalPresets[rule.mode]) return intervalPresets[rule.mode].label;
  if (rule.mode === "daily") return `每天 ${rule.time}`;
  if (rule.mode === "weekly") return `每${weekdays[+rule.weekday]} ${rule.time}`;
  if (rule.mode === "monthly") return `每月 ${rule.day} 日 ${rule.time}`;
  return `Cron · ${cron}`;
}
function inputFor(schedule) {
  const { name = "", account_id, prompt, cron, timezone, enabled, publication_type = "image" } = schedule;
  return { name, account_id, prompt, cron, timezone, enabled, publication_type,
    image_count: publication_type === "long_text" ? 0 : savedCount(schedule.image_count) };
}
const scheduleName = (schedule) => schedule.name || schedule.prompt?.slice(0, 30) || "未命名计划";

function NextRun({ api, token, cron, timezone }) {
  const [result, setResult] = useState(null);
  useEffect(() => {
    if (!cron || !timezone) return;
    const request = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const data = await api("/schedules/next", { method: "POST", body: { cron, timezone }, token, signal: request.signal });
        const date = new Date(data?.next_run_at || "");
        const label = date.toLocaleString("zh-CN", { timeZone: timezone, hour12: false });
        if (!Number.isFinite(date.getTime())) throw new Error("服务未返回有效时间");
        if (!request.signal.aborted) setResult(<time dateTime={data.next_run_at}>{label}（{timezone}）</time>);
      } catch (error) {
        if (!request.signal.aborted) setResult(`无法计算：${error.message}`);
      }
    }, 250);
    return () => { clearTimeout(timer); request.abort(); };
  }, [api, token, cron, timezone]);
  return <p className="schedule-next" aria-live="polite">下次执行（启用后）：{result || (!timezone ? "无法读取时区，请检查系统时间设置后重新打开计划。" : cron ? "正在计算…" : "请填写执行规则")}</p>;
}

function TrialPreview({ api, token, prompt, account, publicationType, imageCount, busy }) {
  const request = useRef(null);
  const [loading, setLoading] = useState(false);
  const [example, setExample] = useState(null);
  const [error, setError] = useState("");
  useLayoutEffect(() => () => request.current?.abort(), []);
  const preview = async () => {
    if (request.current || busy || !prompt.trim()) return;
    const controller = new AbortController();
    request.current = controller;
    setLoading(true);
    setExample(null);
    setError("");
    try {
      const data = await api("/schedules/preview", { method: "POST", token, signal: controller.signal,
        body: { prompt: prompt.trim(), ...(account && { account_id: account.id }), publication_type: publicationType, image_count: imageCount } });
      if (!data?.title && !data?.content) throw new Error("服务未返回试写内容");
      if (!controller.signal.aborted) setExample(data);
    } catch (error) {
      if (!controller.signal.aborted) setError(error.message);
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setLoading(false);
    }
  };
  return <aside className="schedule-trial" aria-label="试写预览">
    <div className="schedule-heading">
      <h3>试写预览</h3>
      <button type="button" className="button" disabled={busy || loading || !prompt.trim()} onClick={preview}>试写一篇</button>
    </div>
    <ToastNotice active={loading} notice={trialProgress} />
    {error && <p role="alert" className="schedule-error">试写失败：{error}</p>}
    <NotePreview placeholder={!example} title={example?.title} content={example?.content} tags={example?.tags}
      imageDataURLs={example?.image_data_urls} accountName={account?.name || "未选择账号"} publicationType={publicationType}
      caption={example ? "试写示例 · 未发布" : "排版占位 · 未生成"} />
    <p className="helper">{publicationType === "long_text" ? "试写长文只使用已配置的文字模型。" : "试写图文会调用已配置的文字模型和生图服务。"}试写不会发布，正式执行时会重新创作。不试写也能保存计划。</p>
  </aside>;
}

function missingModels(settings, type) {
  if (!settings) return null;
  const kinds = type === "image" ? ["text", "image"] : ["text"];
  return kinds.filter((kind) => {
    const config = settings[kind];
    return !config?.base_url?.trim() || !config.model?.trim() || !config.has_api_key;
  }).map((kind) => kind === "text" ? "文字模型" : "生图模型");
}

function SetupHint({ missing, needsAccount }) {
  if (!missing) return null;
  if (missing.length) return <p className="schedule-warning">请先到<a href="#settings">设置</a>中配置{missing.join("和")}。</p>;
  return needsAccount ? <p className="schedule-warning">试写无需添加账号，保存计划请先<a href="#accounts">添加账号</a>。</p> : null;
}

function ScheduleForm({ schedule, accounts, settings, needsAccount, busy, api, token, active, onSave, onCancel }) {
  const [form, setForm] = useState(() => ({
    name: "", account_id: accounts[0]?.id || "", prompt: "", publication_type: "image",
    ...schedule, ...cadence(schedule?.cron),
    timezone: schedule?.timezone || computerTimezone(), image_count: savedCount(schedule?.image_count),
  }));
  const cron = cronFor(form);
  const timezone = form.timezone;
  const imageCount = form.publication_type === "long_text" ? 0 : form.image_count;
  const missing = missingModels(settings, form.publication_type);
  const change = (key, value) => setForm((previous) => ({ ...previous, [key]: value }));
  const account = accounts.find((item) => item.id === form.account_id);
  const unbound = !account?.user_id;
  return (
    <div className="schedule-editor">
      <form onSubmit={(event) => {
        event.preventDefault();
        const enabled = event.nativeEvent.submitter?.value === "enable";
        if (!timezone || !account || !form.prompt.trim() || (enabled && unbound)) return;
        onSave({ ...inputFor(form), name: form.name.trim(), prompt: form.prompt.trim(), timezone, cron, enabled });
      }}>
        <SetupHint missing={missing} needsAccount={needsAccount} />
        <fieldset disabled={Boolean(busy)} className="schedule-fields">
          <label htmlFor="schedule-prompt">创作提示词</label>
          <textarea id="schedule-prompt" required rows={8} aria-describedby="schedule-prompt-help" value={form.prompt} onChange={(event) => change("prompt", event.target.value)}
            placeholder="例如：给第一次做早餐的上班族写一道十分钟食谱，写清食材分量和步骤，像朋友分享一样自然。" />
          <p id="schedule-prompt-help" className="helper">用自己的话描述每次想写什么、写给谁，以及希望怎么写。</p>
          <div className="schedule-form-grid">
            <div><label htmlFor="schedule-name">计划名称（选填）</label><input id="schedule-name" value={form.name} onChange={(event) => change("name", event.target.value)} /></div>
            <div><label htmlFor="schedule-account">发布账号</label><Select id="schedule-account" required value={form.account_id} onChange={(event) => change("account_id", event.target.value)}>
              <option value="">请选择账号</option>
              {schedule && !accounts.some((item) => item.id === form.account_id) && <option value={form.account_id}>{schedule.account_name || form.account_id}（不可用）</option>}
              {accounts.map((item) => <option key={item.id} value={item.id}>{item.name}{item.user_id ? "" : "（尚未登录绑定）"}</option>)}
            </Select></div>
          </div>
          <div className="schedule-form-grid">
            <div><label htmlFor="schedule-publication-type">发布类型</label>
              <Select id="schedule-publication-type" value={form.publication_type} onChange={(event) => change("publication_type", event.target.value)}>
                <option value="image">图文</option><option value="long_text">长文 · 原生文字排版</option>
              </Select></div>
            {imageCount > 0 && <div><label htmlFor="schedule-image-count">配图张数</label>
              <Select id="schedule-image-count" value={imageCount} onChange={(event) => change("image_count", Number(event.target.value))}>
                {imageCounts.map((count) => <option key={count} value={count}>{count} 张</option>)}
              </Select></div>}
          </div>
          <p className="helper">{imageCount ? `试写和正式发布都会生成 ${imageCount} 张配图。张数越多，通常耗时越长，费用也越高。` : "使用平台原生长文排版，不调用生图模型。"}</p>
          <div className="schedule-form-grid">
            <div><label htmlFor="schedule-mode">执行频率</label><Select id="schedule-mode" value={form.mode} onChange={(event) => change("mode", event.target.value)}>
              <option value="daily">每天</option><option value="weekly">每周</option><option value="monthly">每月</option>
              {Object.entries(intervalPresets).map(([mode, preset]) => <option key={mode} value={mode}>{preset.label}</option>)}
              <option value="custom">自定义 Cron</option>
            </Select></div>
            {form.mode !== "custom" && !intervalPresets[form.mode] && <div><label htmlFor="schedule-time">执行时间</label><input id="schedule-time" type="time" required value={form.time} onChange={(event) => change("time", event.target.value)} /></div>}
            {form.mode === "weekly" && <div><label htmlFor="schedule-weekday">星期</label><Select id="schedule-weekday" value={form.weekday} onChange={(event) => change("weekday", event.target.value)}>{weekdays.map((day, index) => <option value={index} key={day}>{day}</option>)}</Select></div>}
            {form.mode === "monthly" && <div><label htmlFor="schedule-day">每月日期</label><input id="schedule-day" type="number" min="1" max="31" step="1" required value={form.day} onChange={(event) => change("day", event.target.value)} /></div>}
          </div>
          {form.mode === "custom" && <><label htmlFor="schedule-cron">Cron 表达式</label><input id="schedule-cron" required value={form.cron} onChange={(event) => change("cron", event.target.value)} /><p className="helper">五个字段：分 时 日 月 星期。例如 0 9 * * 1-5 表示工作日 09:00。</p></>}
          {intervalPresets[form.mode] && <p className="helper">{intervalPresets[form.mode].hint}启用后会频繁调用模型并自动发布。</p>}
          {form.mode === "monthly" && <p className="helper">当月没有该日期时跳过该月。</p>}
          <p className="helper">服务离线时错过的时间不会补发；失败或结果未知时不会自动重试。</p>
          {active && <NextRun key={JSON.stringify([cron, timezone])} {...{ api, token, cron, timezone }} />}
          {account && unbound && !missing?.length && <p className="schedule-warning">此账号尚未登录绑定，可先保存为暂停，再到<a href="#accounts">账号页</a>完成登录。</p>}
          <p className="schedule-consent">启用后将按提示词自动创作并发布，无需逐次审核。暂停保存不会安排发布。</p>
          <div className="button-group">
            <button type="submit" value="pause" className="button" disabled={!timezone || !account || !form.prompt.trim()}>保存为暂停</button>
            <button type="submit" value="enable" className="button primary" disabled={!timezone || unbound || !form.prompt.trim()}>保存并启用</button>
            <button type="button" className="button" onClick={onCancel}>取消编辑</button>
          </div>
        </fieldset>
      </form>
      <TrialPreview key={JSON.stringify([form.prompt, account?.id, form.publication_type, imageCount])} api={api} token={token}
        prompt={form.prompt} account={account} publicationType={form.publication_type} imageCount={imageCount} busy={Boolean(busy || missing?.length)} />
    </div>
  );
}

function RunRecord({ run, api, token }) {
  const [expanded, setExpanded] = useState(false);
  return (
    <article className="schedule-run" aria-label={`执行记录：${run.title || time(run.scheduled_at)}`}>
      <div className="schedule-heading"><h3>{run.title || "尚未生成标题"}</h3><span className={`schedule-status ${run.status}`}>{statuses[run.status] || run.status}</span></div>
      <p className="muted">{run.account_name || run.account_id} · {publicationLabel(run.snapshot?.publication_type)} · {stages[run.stage] || run.stage}</p>
      <dl className="schedule-meta">
        <div><dt>计划时间</dt><dd>{time(run.scheduled_at)}</dd></div>
        <div><dt>开始时间</dt><dd>{time(run.started_at)}</dd></div>
        <div><dt>结束时间</dt><dd>{time(run.finished_at)}</dd></div>
      </dl>
      {(run.title || run.content || run.images?.length > 0) && <details className="schedule-reference" onToggle={(event) => setExpanded(event.currentTarget.open)}>
        <summary>笔记预览</summary>
        {expanded && <NotePreview title={run.title} content={run.content} tags={run.tags} images={run.images}
          accountName={run.account_name || run.account_id} accountId={run.account_id} api={api} token={token}
          publicationType={run.snapshot?.publication_type} caption="执行记录" />}
      </details>}
      {run.image_prompt && <details className="schedule-reference"><summary>生图提示词</summary><p className="schedule-prose">{run.image_prompt}</p></details>}
      {run.retry_of_id && <p className="schedule-identifiers muted">重试来源：{run.retry_of_id}</p>}
      {run.error && <p className="schedule-error">执行说明：{run.error}</p>}
      {run.status === "uncertain" && <p className="schedule-warning">发布结果尚未确定，请在小红书账号核对实际结果。此条记录不会自动重试。</p>}
      {run.status === "succeeded" && <p>本次笔记已发布。</p>}
      <PublishedNoteLink result={run.result} />
      {run.sources?.length > 0 && <details className="schedule-reference"><summary>完整参考（{run.sources.length} 篇）</summary>
        {run.sources.map((source, index) => <article key={index} className="schedule-source">
          <h4>{source.title || `参考 ${index + 1}`}</h4>
          <div className="schedule-prose">{typeof source === "string" ? source : source.content || "暂无正文"}</div>
          {source.author && <p className="muted">作者：{source.author}</p>}
          {source.url && <p className="schedule-prose">来源：{source.url}</p>}
          {source.feed_id && <p className="schedule-identifiers muted">参考编号：{source.feed_id}</p>}
          {source.error && <p className="schedule-error">{source.error}</p>}
        </article>)}
      </details>}
      {run.snapshot && <details className="schedule-reference"><summary>本次执行配置</summary><dl className="schedule-meta">
        <div><dt>计划名称</dt><dd>{run.snapshot.name}</dd></div>
        <div><dt>时间规则</dt><dd>{run.snapshot.cron} · {run.snapshot.timezone}</dd></div>
        <div><dt>发布类型</dt><dd>{publicationLabel(run.snapshot.publication_type)}</dd></div>
      </dl><h4>创作提示词</h4><p className="schedule-prose">{run.snapshot.prompt}</p></details>}
      <p className="schedule-identifiers muted">执行编号：{run.id}{run.publish_task_id && <><br />发布任务编号：{run.publish_task_id}</>}</p>
    </article>
  );
}

function ScheduleDetails({ schedules, schedule, api, token, drawer, onClose }) {
  const heading = useRef(null);
  const { selectedId, busy, page } = schedules;
  useLayoutEffect(() => {
    heading.current?.focus({ preventScroll: true });
  }, [selectedId, drawer]);

  const title = `${schedule ? scheduleName(schedule) : "已删除的定时计划"} · 执行记录`;
  const history = (
    <div className="schedule-history" key={`${selectedId}:${page}`}>
      {schedule && <div className="schedule-config">
        <dl className="schedule-meta">
          <div><dt>发布账号 / 类型</dt><dd>{schedule.account_name || schedule.account_id} · {publicationLabel(schedule.publication_type)}</dd></div>
          <div><dt>Cron / 时区</dt><dd>{schedule.cron} · {schedule.timezone}</dd></div>
        </dl>
        <h3>创作提示词</h3>
        <p className="schedule-prose">{schedule.prompt}</p>
      </div>}
      <p className="helper">以下时间按浏览器本地时区显示，计划按设定的时区执行。</p>
      {schedules.runsLoading && <p className="muted">正在读取执行记录…</p>}
      {!schedules.runsLoading && !schedules.runsError && !schedules.total && <p className="muted">暂无执行记录，启用后将按计划执行。</p>}
      {schedules.runs.map((run) => <RunRecord key={run.id} run={run} api={api} token={token} />)}
      {schedules.total > 0 && <nav className="schedule-pagination" aria-label="执行记录分页">
        <button className="button" type="button" disabled={schedules.runsLoading || Boolean(busy) || page <= 1} onClick={() => schedules.setPage(page - 1)}>上一页</button>
        <span>第 {page} / {schedules.pages} 页 · 共 {schedules.total} 次</span>
        <button className="button" type="button" disabled={schedules.runsLoading || Boolean(busy) || page >= schedules.pages} onClick={() => schedules.setPage(page + 1)}>下一页</button>
      </nav>}
    </div>
  );

  if (drawer) {
    return (
      <Dialog id="schedule-detail" className="schedule-detail-drawer" open busy={busy} title={title} closeLabel="关闭详情" closeOnBackdrop onClose={onClose}>
        {history}
      </Dialog>
    );
  }
  return (
    <section id="schedule-detail" className="schedule-detail" aria-labelledby="schedule-detail-title" onKeyDown={(event) => {
      if (event.key === "Escape" && !busy) onClose();
    }}>
      <div className="schedule-heading schedule-detail-heading">
        <h2 id="schedule-detail-title" tabIndex={-1} ref={heading}>{title}</h2>
        <button className="button" type="button" disabled={Boolean(busy)} onClick={onClose}>关闭详情</button>
      </div>
      {history}
    </section>
  );
}

function SchedulePage({ api, token, active, accounts, accountsLoading, settings, createRequest, consumedRequest }) {
  const needsAccount = !accountsLoading && !accounts.length;
  const schedules = useSchedules({ api, token, active });
  const [editor, setEditor] = useState(null);
  const [deleting, setDeleting] = useState("");
  const [editorVersion, setEditorVersion] = useState(0);
  const { select } = schedules;
  const openEditor = useCallback((schedule) => {
    select("");
    setEditor(schedule);
    setEditorVersion((value) => value + 1);
    setDeleting("");
  }, [select]);
  useEffect(() => {
    if (!createRequest) consumedRequest.current = 0;
    else if (active && createRequest !== consumedRequest.current) {
      consumedRequest.current = createRequest;
      openEditor({});
    }
  }, [active, createRequest, consumedRequest, openEditor]);
  const selected = schedules.schedules.find((item) => item.id === schedules.selectedId);
  const detailDrawer = useSyncExternalStore(subscribeDetailDrawer, getDetailDrawer);
  const showDetail = active && Boolean(schedules.selectedId);
  const closingDetail = useRef("");
  useLayoutEffect(() => {
    if (!active || schedules.selectedId || !closingDetail.current) return;
    const trigger = document.getElementById(`schedule-detail-trigger-${closingDetail.current}`);
    (trigger || document.getElementById("schedules-title"))?.focus();
    closingDetail.current = "";
  }, [active, schedules.selectedId]);
  const closeDetail = () => {
    closingDetail.current = schedules.selectedId;
    schedules.select("");
  };
  const errorNotice = useMemo(() => {
    const error = schedules.error || (schedules.selectedId && schedules.runsError);
    return error ? { message: `读取定时计划失败：${error}`, type: "error" } : null;
  }, [schedules.error, schedules.selectedId, schedules.runsError]);
  const save = async (input) => {
    const id = editor?.id;
    const saved = await schedules.mutate("save", id ? `/schedules/${encodeURIComponent(id)}` : "/schedules", { method: id ? "PUT" : "POST", body: input }, input.enabled ? "定时计划已保存，将按计划自动发布。" : "定时计划已保存为暂停。");
    if (saved) setEditor(null);
  };
  const remove = async (id) => {
    if (await schedules.mutate("delete", `/schedules/${encodeURIComponent(id)}`, { method: "DELETE" }, "定时计划已删除，历史执行记录仍保留。")) {
      setDeleting("");
      if (editor?.id === id) setEditor(null);
    }
  };
  const retry = async (schedule) => {
    if (!canRetry(schedule)) return;
    if (await schedules.mutate(`retry-${schedule.id}`, `/schedules/${encodeURIComponent(schedule.id)}/retry`, { method: "POST", body: { run_id: schedule.last_run_id } }, "重试已接收，将按当前计划配置自动创作并发布。原计划启停状态和下次时间不变。")) schedules.select(schedule.id);
  };
  return (
    <div className="schedules-page" aria-busy={schedules.loading}>
      <header className="intro">
        <div>
          <p className="eyebrow">让创作按时发生</p>
          <h1 id="schedules-title" tabIndex={-1}>定时计划</h1>
          <p className="muted">按计划自动创作并发布，离开页面后由服务继续执行。暂停只停止后续计划，已开始的执行会继续。</p>
        </div>
        <div className="button-group"><button className="button" type="button" disabled={schedules.loading || Boolean(schedules.busy)} onClick={schedules.refresh}>刷新</button><button className="button primary" type="button" aria-haspopup="dialog" disabled={Boolean(schedules.busy)} onClick={() => openEditor({})}>新增定时计划</button></div>
      </header>
      <ToastNotice active={active} notice={errorNotice} /><ToastNotice active={active} notice={schedules.notice} />
      <Dialog id="schedule-editor" className="schedule-editor-dialog" open={active && Boolean(editor)}
        title={editor?.id ? "编辑定时计划" : "新增定时计划"} closeLabel="关闭计划编辑窗口" busy={Boolean(schedules.busy)} onClose={() => setEditor(null)}>
        {editor && <ScheduleForm key={editorVersion} api={api} token={token} active={active} schedule={editor.id ? editor : null} accounts={accounts} settings={settings} needsAccount={needsAccount} busy={schedules.busy} onSave={save} onCancel={() => setEditor(null)} />}
      </Dialog>
      {!editor && !schedules.loading && !schedules.error && <SetupHint missing={missingModels(settings, schedules.schedules.length ? null : "image")} needsAccount={needsAccount} />}
      {!schedules.loading && !schedules.error && !schedules.schedules.length && <div className="card schedules-empty"><h2>还没有定时计划</h2><p className="muted">填写创作提示词和执行时间，模型将自动创作并发布。</p></div>}
      <div className={`schedule-layout${showDetail && !detailDrawer ? " has-detail" : ""}`}>
        <div className="schedule-list">
          {schedules.schedules.map((schedule) => {
            const expanded = schedules.selectedId === schedule.id;
            return <article key={schedule.id} className={`schedule-item${expanded ? " selected" : ""}`} aria-label={`定时计划：${scheduleName(schedule)}`}>
              <div className="schedule-heading"><h2>{scheduleName(schedule)}</h2><span className={`schedule-status ${schedule.enabled ? "enabled" : "paused"}`}>{schedule.enabled ? "已启用" : "已暂停"}</span></div>
              <p className="muted">{schedule.account_name || schedule.account_id} · {publicationLabel(schedule.publication_type)} · {ruleLabel(schedule.cron)} · {schedule.timezone}</p>
              <dl className="schedule-meta"><div><dt>下次执行</dt><dd>{schedule.enabled ? time(schedule.next_run_at) : "已暂停"}</dd></div><div><dt>上次执行</dt><dd>{time(schedule.last_run_at)}</dd></div></dl>
              {schedule.configuration_error && <p className="schedule-error">配置问题：{schedule.configuration_error} <a href="#settings">前往设置</a></p>}
              {schedule.last_run_status && <p className="muted">最近执行：{statuses[schedule.last_run_status] || schedule.last_run_status}</p>}
              {schedule.last_run_error && <p className="schedule-error">最近执行说明：{schedule.last_run_error}</p>}
              <div className="button-group">
                <button
                  id={`schedule-detail-trigger-${schedule.id}`} className="button" type="button" disabled={Boolean(schedules.busy)}
                  aria-expanded={expanded} aria-controls={showDetail ? "schedule-detail" : undefined} aria-haspopup={detailDrawer ? "dialog" : undefined}
                  onClick={expanded ? closeDetail : () => { setEditor(null); schedules.select(schedule.id); }}
                >详情与执行记录</button>
                <button className="button" type="button" aria-haspopup="dialog" disabled={Boolean(schedules.busy)} onClick={() => openEditor(schedule)}>编辑</button>
                <button className="button" type="button" disabled={Boolean(schedules.busy)} onClick={() => schedules.mutate(`toggle-${schedule.id}`, `/schedules/${encodeURIComponent(schedule.id)}`, { method: "PUT", body: { ...inputFor(schedule), enabled: !schedule.enabled } }, schedule.enabled ? "已暂停后续执行，已开始的任务会继续。" : "定时计划已启用，将按计划自动发布。")}>{schedule.enabled ? "暂停" : "启用"}</button>
                {canRetry(schedule) && <button className="button" type="button" disabled={Boolean(schedules.busy)} onClick={() => retry(schedule)}>{schedules.busy === `retry-${schedule.id}` ? "提交重试中…" : "重试最近执行"}</button>}
                <button className="button danger" type="button" disabled={Boolean(schedules.busy)} onClick={() => setDeleting(schedule.id)}>删除</button>
              </div>
              {canRetry(schedule) && <p className="helper">重试将使用当前配置重新创作并自动发布，保留原执行记录，不改变计划启停状态。</p>}
              {deleting === schedule.id && <div className="schedule-delete" role="group" aria-label={`确认删除 ${scheduleName(schedule)}`}><p>删除「{scheduleName(schedule)}」并停止后续计划？执行记录会保留；正在执行时无法删除。</p><div className="button-group"><button className="button danger" type="button" disabled={Boolean(schedules.busy)} onClick={() => remove(schedule.id)}>确认删除</button><button className="button" type="button" disabled={Boolean(schedules.busy)} onClick={() => setDeleting("")}>取消删除</button></div></div>}
            </article>;
          })}
        </div>
        {showDetail && <ScheduleDetails schedules={schedules} schedule={selected} api={api} token={token} drawer={detailDrawer} onClose={closeDetail} />}
      </div>
    </div>
  );
}

export default function Schedules(props) {
  const consumedRequest = useRef(0);
  return <SchedulePage key={props.token} {...props} consumedRequest={consumedRequest} />;
}

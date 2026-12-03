import { useEffect, useRef, useState } from "react";
import { Dialog, PublishedNoteLink } from "./components.jsx";
import NotePreview from "./NotePreview.jsx";
import "./overview.css";

const statusText = {
  running: "执行中",
  queued: "排队中",
  publishing: "发布中",
  succeeded: "已发布",
  failed: "失败",
  uncertain: "结果待核对",
  skipped: "已跳过",
};
const date = (value) =>
  new Date(value).toLocaleString("zh-CN", {
    month: "numeric",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });

function HistoryPreview({ record, api, token, onClose }) {
  const [note, setNote] = useState(null);
  const [error, setError] = useState("");
  useEffect(() => {
    const ctrl = new AbortController();
    api(`/overview/records/${record.kind}/${encodeURIComponent(record.id)}`, {
      signal: ctrl.signal,
      token,
    })
      .then((data) => {
        if (!ctrl.signal.aborted) setNote(data);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) setError(err.message);
      });
    return () => ctrl.abort();
  }, [api, token, record.kind, record.id]);
  return (
    <Dialog
      id="history-preview"
      className="overview-preview"
      open
      onClose={onClose}
      title="发布记录"
      closeLabel="关闭发布记录"
      closeOnBackdrop
    >
      <p className="muted">
        {date(record.at)} · {statusText[record.status] || record.status} ·{" "}
        {record.plan_name || "历史发布"}
      </p>
      {record.error && <p className="schedule-error">{record.error}</p>}
      {error ? (
        <p role="alert">{error}</p>
      ) : !note ? (
        <p role="status">正在读取发布记录…</p>
      ) : (
        <>
          {note.title || note.content ? (
            <NotePreview
              title={note.title}
              content={note.content}
              tags={note.tags}
              images={note.images}
              accountId={note.account_id}
              accountName={note.account_name}
              publicationType={note.publication_type}
              api={api}
              token={token}
              caption="本次记录的内容"
            />
          ) : (
            <p>这次执行未生成笔记。</p>
          )}
          <PublishedNoteLink result={note.result} />
        </>
      )}
    </Dialog>
  );
}

function ReviewDialog({ item, api, token, onClose, onDone }) {
  const [confirmed, setConfirmed] = useState(false),
    [busy, setBusy] = useState(false),
    [error, setError] = useState("");
  const request = useRef(null);
  useEffect(() => () => request.current?.abort(), []);
  async function unlock() {
    if (!confirmed || request.current) return;
    const ctrl = new AbortController();
    request.current = ctrl;
    setBusy(true);
    setError("");
    try {
      await api(`/accounts/${item.account_id}/review-publication`, {
        method: "POST",
        token,
        signal: ctrl.signal,
        body: { revision: item.revision, confirmed: true },
      });
      if (!ctrl.signal.aborted) onDone();
    } catch (e) {
      if (!ctrl.signal.aborted) setError(e.message);
    } finally {
      request.current = null;
      if (!ctrl.signal.aborted) setBusy(false);
    }
  }
  return (
    <Dialog
      open
      id="review-publication"
      title="核对发布结果"
      busy={busy}
      onClose={onClose}
    >
      <p>
        请先到小红书查看「{item.account_name}」的实际发布记录
        {item.title ? `，核对《${item.title}》` : ""}。
      </p>
      <p className="muted">
        解除保护只允许今后的计划继续发布。这条记录仍保留为结果未知，不会重新发送。
      </p>
      <label className="schedule-checkbox">
        <input
          type="checkbox"
          checked={confirmed}
          disabled={busy}
          onChange={(e) => setConfirmed(e.target.checked)}
        />
        我已核对该账号的实际发布结果
      </label>
      {error && <p role="alert">{error}</p>}
      <div className="dialog-actions">
        <button className="button" disabled={busy} onClick={onClose}>
          取消
        </button>
        <button
          className="button primary"
          disabled={!confirmed || busy}
          onClick={unlock}
        >
          确认解除保护
        </button>
      </div>
    </Dialog>
  );
}

function OverviewPage({ api, token, onCreate }) {
  const [page, setPage] = useState(1),
    [version, refresh] = useState(0),
    [data, setData] = useState(null),
    [error, setError] = useState("");
  const [record, setRecord] = useState(null),
    [review, setReview] = useState(null);
  useEffect(() => {
    let timer,
      controller,
      disposed = false;
    async function load() {
      if (document.hidden || disposed) return;
      controller?.abort();
      const req = new AbortController();
      controller = req;
      try {
        const response = await api(`/overview?page=${page}`, {
          token,
          signal: req.signal,
        });
        if (!req.signal.aborted && !disposed) {
          if (!response.overview) throw new Error("工作台响应不完整");
          const pages = Math.max(
            1,
            Math.ceil(response.overview.total / response.page_size),
          );
          if (page > pages) {
            setPage(pages);
            return;
          }
          setData(response);
          setError("");
        }
      } catch (e) {
        if (!req.signal.aborted && !disposed) setError(e.message);
      } finally {
        if (!disposed && !req.signal.aborted && !document.hidden)
          timer = window.setTimeout(load, 10000);
      }
    }
    function visibility() {
      clearTimeout(timer);
      controller?.abort();
      if (!document.hidden) load();
    }
    load();
    document.addEventListener("visibilitychange", visibility);
    return () => {
      disposed = true;
      clearTimeout(timer);
      controller?.abort();
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [api, token, page, version]);
  const report = data?.overview;
  function move(p) {
    setData(null);
    setError("");
    setPage(p);
  }
  return (
    <div className="overview-page">
      <header className="overview-heading">
        <div>
          <h1 id="workspace-title" tabIndex={-1}>
            工作台
          </h1>
          <p className="muted">
            查看所有账号的内容计划、下一次发布和执行结果。
          </p>
        </div>
        {report?.plans > 0 && (
          <button className="button primary" onClick={onCreate}>
            创建计划
          </button>
        )}
      </header>
      {error && (
        <p role="alert">
          {error}{" "}
          <button
            className="button small"
            onClick={() => refresh((v) => v + 1)}
          >
            重新读取
          </button>
        </p>
      )}
      {!report && !error && (
        <p role="status" className="muted">
          正在读取工作台…
        </p>
      )}
      {report && (
        <>
          {report.needs_review.length > 0 && (
            <section className="overview-review">
              <h2>需要核对发布结果</h2>
              {report.needs_review.map((item) => (
                <div key={item.account_id}>
                  <span>
                    {item.account_name}
                    {item.title ? `：《${item.title}》` : ""}
                  </span>
                  <button
                    className="button small"
                    onClick={() => setReview(item)}
                  >
                    核对结果
                  </button>
                </div>
              ))}
            </section>
          )}
          {report.plans === 0 && (
            <section className="overview-welcome">
              <h2>创建第一个内容计划</h2>
              <p>
                选一个账号，写下每次想发什么。先试写看看，满意后再启用时间表。
              </p>
              <button className="button" onClick={onCreate}>
                创建第一个计划
              </button>
            </section>
          )}
          {(report.plans > 0 || report.total > 0) && (
            <>
              <dl className="overview-totals">
                <div>
                  <dt>近 7 天成功发布</dt>
                  <dd>
                    {report.published_last_7_days}
                    <small>篇</small>
                  </dd>
                </div>
                <div>
                  <dt>启用中的计划</dt>
                  <dd>
                    {report.enabled_plans}
                    <small>个</small>
                  </dd>
                </div>
              </dl>
              <section className="overview-section">
                <h2>接下来要发布</h2>
                {report.upcoming.length ? (
                  <ol className="overview-upcoming">
                    {report.upcoming.map((p, i) => (
                      <li key={i}>
                        <time dateTime={p.next_run_at}>
                          {date(p.next_run_at)}
                        </time>
                        <strong>{p.name}</strong>
                        <span>{p.account_name}</span>
                      </li>
                    ))}
                  </ol>
                ) : (
                  <p className="muted">
                    暂无启用的计划。<a href="#schedules">查看定时计划</a>
                  </p>
                )}
              </section>
            </>
          )}
          {(report.plans > 0 || report.total > 0) && (
            <section className="overview-section">
              <h2>发布记录</h2>
              {!report.records.length ? (
                <p className="muted">计划首次执行后，记录会出现在这里。</p>
              ) : (
                <ul className="overview-records">
                  {report.records.map((r) => (
                    <li key={r.kind + r.id}>
                      <button onClick={() => setRecord(r)}>
                        <span>
                          <strong>
                            {r.title || r.plan_name || "未生成标题"}
                          </strong>
                          <small>
                            {r.account_name} · {r.plan_name || "历史发布"}
                          </small>
                        </span>
                        <span className={`schedule-status ${r.status}`}>
                          {statusText[r.status] || r.status}
                        </span>
                        <time dateTime={r.at}>{date(r.at)}</time>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
              {report.total > data.page_size && (
                <nav className="schedule-pagination" aria-label="发布记录分页">
                  <button
                    className="button small"
                    disabled={page <= 1}
                    onClick={() => move(page - 1)}
                  >
                    上一页
                  </button>
                  <span>
                    {page} / {Math.ceil(report.total / data.page_size)}
                  </span>
                  <button
                    className="button small"
                    disabled={page * data.page_size >= report.total}
                    onClick={() => move(page + 1)}
                  >
                    下一页
                  </button>
                </nav>
              )}
            </section>
          )}
        </>
      )}
      {record && (
        <HistoryPreview
          key={record.kind + record.id}
          record={record}
          api={api}
          token={token}
          onClose={() => setRecord(null)}
        />
      )}
      {review && (
        <ReviewDialog
          item={review}
          api={api}
          token={token}
          onClose={() => setReview(null)}
          onDone={() => {
            setReview(null);
            refresh((v) => v + 1);
          }}
        />
      )}
    </div>
  );
}

export default function Overview(props) {
  return props.active === false ? null : (
    <OverviewPage key={props.token} {...props} />
  );
}

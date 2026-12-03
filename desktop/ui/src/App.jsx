import { useEffect, useRef, useState } from "react";
import Overview from "./Overview.jsx";
import Settings from "./Settings.jsx";
import Accounts from "./accounts/Accounts.jsx";
import Schedules from "./Schedules.jsx";
import { useSettings } from "./useSettings.js";
import { useAccountContext } from "./useAccountContext.js";
import logo from "./assets/logo-128.png";
import { NotificationHost, ToastNotice } from "./notifications.jsx";

const storageWarning = {
  message:
    "浏览器本地存储不可用或空间不足。本次仍可继续使用，但重启后可能需要重新填写服务访问令牌。",
  type: "warning",
};

const pages = { workspace: "工作台", schedules: "定时计划", accounts: "账号", settings: "设置" };
const currentPage = () =>
  Object.hasOwn(pages, location.hash.slice(1))
    ? location.hash.slice(1)
    : "workspace";

function NavIcon({ page }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {page === "workspace" ? (
        <>
          <rect x="3" y="3" width="7" height="7" rx="1.5" />
          <rect x="14" y="3" width="7" height="7" rx="1.5" />
          <rect x="3" y="14" width="7" height="7" rx="1.5" />
          <rect x="14" y="14" width="7" height="7" rx="1.5" />
        </>
      ) : page === "accounts" ? (
        <>
          <circle cx="12" cy="8" r="4" />
          <path d="M4 21v-2a8 8 0 0 1 16 0v2" />
        </>
      ) : page === "schedules" ? (
        <>
          <circle cx="12" cy="12" r="9" />
          <path d="M12 7v5l3 2" />
        </>
      ) : (
        <>
          <path d="M5 3v18M12 3v18M19 3v18M2 8h6M9 16h6M16 8h6" />
          <circle cx="5" cy="8" r="2" fill="currentColor" stroke="none" />
          <circle cx="12" cy="16" r="2" fill="currentColor" stroke="none" />
          <circle cx="19" cy="8" r="2" fill="currentColor" stroke="none" />
        </>
      )}
    </svg>
  );
}

export default function App() {
  const config = useSettings();
  return <DesktopShell key={config.settings.token} config={config} />;
}

function DesktopShell({ config }) {
  const [page, setPage] = useState(currentPage);
  const [createRequest, setCreateRequest] = useState(0);
  const { api, settings: { token } } = config;
  const { account, manager } = useAccountContext({ api, token, active: page === "accounts", busy: config.busy });
  const { accounts, selectedAccount } = manager;
  const uiBusy = config.busy || Boolean(manager.managing);
  const route = useRef(null);
  route.current = { page, busy: uiBusy };
  const previousPage = useRef(page);

  useEffect(() => {
    function onHashChange() {
      if (route.current.busy) {
        history.replaceState(null, "", `#${route.current.page}`);
        return;
      }
      const next = currentPage();
      if (location.hash !== `#${next}`) history.replaceState(null, "", `#${next}`);
      setPage(next);
    }
    onHashChange();
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  useEffect(() => {
    document.title = `${pages[page]} · 红薯创作台`;
    if (previousPage.current !== page) {
      window.scrollTo({ top: 0, behavior: "instant" });
      document
        .querySelector(`[data-view="${page}"] h1`)
        ?.focus({ preventScroll: true });
      previousPage.current = page;
    }
  }, [page]);

  function navigate(next) {
    if (!uiBusy) location.hash = next;
  }

  function createSchedule() {
    if (uiBusy) return;
    setCreateRequest((value) => value + 1);
    navigate("schedules");
  }

  return (
    <div className={`app-shell${uiBusy ? " working" : ""}`}>
      <aside className="sidebar" aria-label="主导航">
        <a
          className="brand"
          href="#workspace"
          aria-label="红薯创作台首页"
          onClick={(event) => {
            event.preventDefault();
            navigate("workspace");
          }}
        >
          <img className="brand-mark" src={logo} alt="" width="36" height="36" />
          <span>
            红薯创作台<small>CREATOR STUDIO</small>
          </span>
        </a>
        <nav className="sidebar-nav schedules-navigation" aria-label="页面导航">
          {Object.entries(pages).map(([key, label]) => (
            <button
              type="button"
              key={key}
              className="nav-item"
              data-page={key}
              aria-current={page === key ? "page" : undefined}
              disabled={uiBusy}
              onClick={() => navigate(key)}
            >
              <NavIcon page={key} />
              <span>{label}</span>
              {key === "accounts" && (
                <span
                  className={`status-dot${account.loggedIn ? " connected" : ""}`}
                  aria-hidden="true"
                />
              )}
            </button>
          ))}
        </nav>
        <div className="sidebar-footer">
          <span className="sidebar-footer-mark"></span>让灵感成为好笔记
        </div>
      </aside>
      <header className="topbar">
        <span className="page-label">{pages[page]}</span>
        <div className="topbar-meta">
          <span className="current-account" aria-label="当前账号">
            <span
              className={`status-dot${account.loggedIn ? " connected" : ""}`}
              aria-hidden="true"
            />
            {selectedAccount
              ? `当前账号 · ${selectedAccount.name}${selectedAccount.nickname ? ` / ${selectedAccount.nickname}` : ""}`
              : "尚未选择账号"}
          </span>
        </div>
      </header>
      <main className="workspace">
        <ToastNotice active={!config.persistenceAvailable} notice={storageWarning} />
        <section
          className="page-view"
          data-view="workspace"
          aria-label="工作台"
          hidden={page !== "workspace"}
        >
          <Overview api={api} token={token} active={page === "workspace"} onCreate={createSchedule} />
        </section>
        <section
          className="page-view"
          data-view="schedules"
          aria-labelledby="schedules-title"
          hidden={page !== "schedules"}
        >
          <Schedules api={api} token={token} active={page === "schedules"} accounts={accounts} accountsLoading={manager.loading}
            settings={config.settingsReady ? config.settings : null} createRequest={createRequest} />
        </section>
        <section
          className="page-view"
          data-view="accounts"
          aria-labelledby="accounts-title"
          hidden={page !== "accounts"}
        >
          <Accounts account={account} manager={manager} busy={config.busy} />
        </section>
        <section
          className="page-view settings-page"
          data-view="settings"
          aria-labelledby="settings-title"
          hidden={page !== "settings"}
        >
          <Settings config={config} active={page === "settings"} />
        </section>
      </main>
      <NotificationHost />
    </div>
  );
}

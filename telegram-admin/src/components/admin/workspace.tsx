"use client";

import {
  Check,
  ChevronRight,
  LogOut,
  Menu,
  Plus,
  RefreshCw,
  ShieldCheck,
  X,
} from "lucide-react";
import { api } from "@/lib/api";
import { nav, useAdmin } from "@/components/admin/controller";
import { Overview } from "@/components/admin/overview";
import { UsersPanel } from "@/components/admin/users";
import { PlansPanel } from "@/components/admin/plans";
import { PaymentsPanel } from "@/components/admin/payments";
import { HistoryPanel } from "@/components/admin/history";
import { ActivityPanel } from "@/components/admin/activity";
import { UserDrawer } from "@/components/admin/user-drawer";
import { PlanEditor } from "@/components/admin/plan-editor";
import { OrderEditor } from "@/components/admin/order-editor";
import { ResultDialog } from "@/components/admin/result-dialog";
import { ConfirmDialog } from "@/components/admin/confirm-dialog";

export function Workspace() {
  const {
    session,
    setSession,
    tab,
    mobile,
    setMobile,
    loading,
    error,
    setError,
    toast,
    overview,
    setOldPlan,
    setPlanForm,
    load,
    go,
    activeTab,
  } = useAdmin();
  return (
    <div className="shell">
      <aside className={"sidebar " + (mobile ? "open" : "")}>
        <div className="side-head">
          <div className="brand-mark small">
            <ShieldCheck size={19} />
          </div>
          <div>
            <div className="brand-title">Tracing Bot</div>
            <span>Admin workspace</span>
          </div>
          <button
            className="icon-btn mobile-close"
            aria-label="Close menu"
            onClick={() => setMobile(false)}
          >
            <X size={18} />
          </button>
        </div>
        <div className="nav-label">WORKSPACE</div>
        <nav>
          {nav.map((n) => {
            const Icon = n.icon;
            return (
              <button
                key={n.id}
                className={"nav-item " + (tab === n.id ? "selected" : "")}
                onClick={() => go(n.id)}
              >
                <Icon size={17} />
                {n.label}
                {n.id === "payments" && overview?.pending_orders ? (
                  <span className="nav-count">{overview.pending_orders}</span>
                ) : null}
              </button>
            );
          })}
        </nav>
        <div className="side-bottom">
          <div className="avatar">A</div>
          <div>
            <div>Administrator</div>
            <small>ID {session}</small>
          </div>
          <button
            className="icon-btn"
            aria-label="Sign out"
            onClick={async () => {
              try {
                await api("logout", { method: "POST", body: "{}" });
              } finally {
                setSession(null);
              }
            }}
          >
            <LogOut size={16} />
          </button>
        </div>
      </aside>
      {mobile && (
        <button
          aria-label="Close navigation"
          className="scrim"
          onClick={() => setMobile(false)}
        />
      )}
      <main className="main">
        <header className="topbar">
          <button
            className="icon-btn menu-btn"
            aria-label="Open navigation"
            onClick={() => setMobile(true)}
          >
            <Menu size={19} />
          </button>
          <div>
            <div className="crumb">
              BOT MANAGEMENT <ChevronRight size={13} />{" "}
              <span>{activeTab?.label}</span>
            </div>
          </div>
          <div className="top-right">
            <span className="connected">
              <span /> Private workspace
            </span>
            <button
              className="icon-btn"
              aria-label="Refresh data"
              onClick={() => void load()}
              disabled={loading}
            >
              <RefreshCw size={16} className={loading ? "spin" : ""} />
            </button>
          </div>
        </header>
        <div className="content">
          <div className="page-heading">
            <div>
              <p className="eyebrow">TRACING BOT</p>
              <h1>{activeTab?.label}</h1>
              <p className="muted">
                {
                  {
                    overview:
                      "Monitor activity and take care of pending requests.",
                    users: "Review accounts, access and daily allowances.",
                    plans: "Manage plan names, pricing and search limits.",
                    payments: "Verify payment references and manage requests.",
                    history: "Review searches across all bot users.",
                    activity: "See administrative actions in this workspace.",
                  }[tab]
                }
              </p>
            </div>
            {tab === "plans" && (
              <button
                className="btn primary"
                onClick={() => {
                  setOldPlan("");
                  setPlanForm({
                    name: "",
                    price_inr: 100,
                    daily_limit: 10,
                    days: 30,
                    active: true,
                  });
                }}
              >
                <Plus size={16} /> New plan
              </button>
            )}
          </div>
          {error && (
            <div className="notice error" role="alert">
              {error}
              <button onClick={() => setError("")} aria-label="Dismiss">
                <X size={15} />
              </button>
            </div>
          )}
          {toast && (
            <div className="toast" role="status">
              <Check size={16} />
              {toast}
            </div>
          )}
          <Overview />
          <UsersPanel />
          <PlansPanel />
          <PaymentsPanel />
          <HistoryPanel />
          <ActivityPanel />
        </div>
      </main>
      <UserDrawer />
      <PlanEditor />
      <OrderEditor />
      <ResultDialog />
      <ConfirmDialog />
    </div>
  );
}

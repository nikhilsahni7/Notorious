import { useAdmin } from "./controller";
import { X, Ban, RefreshCw, FileClock } from "lucide-react";
import { inr, ist } from "@/lib/api";
import { Badge, displayName, userStatus } from "./shared";

export function UserDrawer() {
  const {
    selected,
    setSelected,
    assignment,
    setAssignment,
    plans,
    openDialog,
    mutate,
    refreshUser,
    dailyLimit,
    setDailyLimit,
    custom,
    setCustom,
    askUser,
    go,
    setInput,
    setSearch,
  } = useAdmin();
  return (
    <>
      {selected && (
        <div
          className="modal-layer"
          role="presentation"
          onMouseDown={() => setSelected(null)}
        >
          <section
            className="drawer"
            role="dialog"
            aria-modal="true"
            aria-label="User details"
            onMouseDown={(e) => e.stopPropagation()}
          >
            <div className="drawer-head">
              <div>
                <p className="eyebrow">USER DETAILS</p>
                <h2>
                  {selected.username
                    ? "@" + selected.username
                    : "Telegram user"}
                </h2>
                <p className="muted">ID {selected.id}</p>
              </div>
              <button
                className="icon-btn"
                aria-label="Close"
                onClick={() => setSelected(null)}
              >
                <X size={18} />
              </button>
            </div>
            <div className="drawer-body">
              <div className="detail-grid">
                <div>
                  <span>Status</span>
                  <Badge text={userStatus(selected)} />
                </div>
                <div>
                  <span>Display name</span>
                  <p>{displayName(selected)}</p>
                </div>
                <div>
                  <span>Username</span>
                  <p>
                    {selected.username
                      ? "@" + selected.username
                      : "Not provided"}
                  </p>
                </div>
                <div>
                  <span>Phone (user-provided)</span>
                  <p>{selected.phone || "Not shared"}</p>
                </div>
                <div>
                  <span>Email (unverified)</span>
                  <p>{selected.email || "Not shared"}</p>
                </div>
                <div>
                  <span>Current plan</span>
                  <p>{selected.plan}</p>
                </div>
                <div>
                  <span>Used today</span>
                  <p>
                    {selected.used_today} / {selected.daily_limit}
                  </p>
                </div>
                <div>
                  <span>Expires</span>
                  <p>{ist(selected.expires_at)}</p>
                </div>
                <div>
                  <span>Pending payments</span>
                  <p>{selected.pending_orders}</p>
                </div>
                <div>
                  <span>Joined</span>
                  <p>{ist(selected.created_at)}</p>
                </div>
              </div>
              <div className="divider" />
              <h3>Access</h3>
              <div className="actions spaced">
                <button
                  className="btn"
                  onClick={() =>
                    askUser(selected, selected.blocked ? "unblock" : "block")
                  }
                >
                  <Ban size={15} />
                  {selected.blocked ? "Unblock" : "Block"}
                </button>
                <button
                  className="btn"
                  onClick={() => askUser(selected, "reset")}
                >
                  <RefreshCw size={15} />
                  Reset today
                </button>
                <button
                  className="btn"
                  onClick={() => {
                    const id = selected.id;
                    go("history");
                    setInput(id);
                    setSearch(id);
                  }}
                >
                  <FileClock size={15} />
                  View history
                </button>
              </div>
              <div className="divider" />
              <h3>Assign a plan</h3>
              <p className="muted">
                Starts immediately. Existing daily usage carries over.
              </p>
              <div className="inline-form">
                <select
                  value={assignment}
                  onChange={(e) => setAssignment(e.target.value)}
                >
                  <option value="">Select an active plan</option>
                  {plans
                    .filter((p) => p.active)
                    .map((p) => (
                      <option key={p.name} value={p.name}>
                        {p.name} · {inr(p.price_inr)}
                      </option>
                    ))}
                </select>
                <button
                  className="btn primary"
                  disabled={!assignment}
                  onClick={() =>
                    openDialog({
                      title: "Assign this plan?",
                      body: `${assignment} starts immediately for this user. Today’s usage carries over.`,
                      confirm: "Assign plan",
                      run: async () => {
                        await mutate(`users/${selected.id}/assign`, {
                          plan: assignment,
                        });
                        await refreshUser(selected.id);
                      },
                    })
                  }
                >
                  Assign
                </button>
              </div>
              <div className="divider" />
              <h3>Daily search limit</h3>
              <p className="muted">
                Keep the current plan and expiry. Usage already made today
                carries over.
              </p>
              <div className="inline-form">
                <input
                  aria-label="New daily search limit"
                  type="number"
                  min="1"
                  max="100000"
                  value={dailyLimit || ""}
                  onChange={(e) => setDailyLimit(Number(e.target.value))}
                  placeholder={String(selected.daily_limit)}
                />
                <button
                  className="btn"
                  disabled={!dailyLimit}
                  onClick={() =>
                    openDialog({
                      title: "Update daily limit?",
                      body: `The daily limit will become ${dailyLimit}. The current plan, expiry and usage stay unchanged.`,
                      confirm: "Update limit",
                      run: async () => {
                        await mutate(`users/${selected.id}/limit`, {
                          daily_limit: dailyLimit,
                        });
                        setDailyLimit(0);
                        await refreshUser(selected.id);
                      },
                    })
                  }
                >
                  Update limit
                </button>
              </div>
              <div className="divider" />
              <h3>Custom access</h3>
              <p className="muted">
                Set a custom name, daily allowance and validity.
              </p>
              <div className="custom-grid">
                <label className="field">
                  Name
                  <input
                    value={custom.plan}
                    onChange={(e) =>
                      setCustom({ ...custom, plan: e.target.value })
                    }
                  />
                </label>
                <label className="field">
                  Searches / day
                  <input
                    type="number"
                    min="1"
                    value={custom.daily_limit}
                    onChange={(e) =>
                      setCustom({
                        ...custom,
                        daily_limit: Number(e.target.value),
                      })
                    }
                  />
                </label>
                <label className="field">
                  Days
                  <input
                    type="number"
                    min="1"
                    value={custom.days}
                    onChange={(e) =>
                      setCustom({ ...custom, days: Number(e.target.value) })
                    }
                  />
                </label>
              </div>
              <button
                className="btn"
                onClick={() =>
                  openDialog({
                    title: "Apply custom access?",
                    body: "This replaces the current plan and carries over usage already made today.",
                    confirm: "Apply access",
                    run: async () => {
                      await mutate(`users/${selected.id}/custom`, custom);
                      await refreshUser(selected.id);
                    },
                  })
                }
              >
                Apply custom access
              </button>
            </div>
          </section>
        </div>
      )}
    </>
  );
}

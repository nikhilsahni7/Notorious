import { useAdmin } from "./controller";
import { ArrowRight, CreditCard, ChevronRight } from "lucide-react";
import { inr, ist } from "@/lib/api";
import { Stat, Badge, Empty } from "./shared";

export function Overview() {
  const { overview, orders, plans, go, setFilter, loading, tab } = useAdmin();
  return (
    <>
      {loading && !overview && tab === "overview" ? (
        <div className="panel state">Loading overview…</div>
      ) : null}
      {tab === "overview" && overview && (
        <>
          <div className="stat-grid">
            <Stat
              label="Users"
              value={overview.users}
              detail={`${overview.active} with active plans`}
              onClick={() => go("users")}
            />
            <Stat
              label="Pending payments"
              value={overview.pending_orders}
              detail="Requests awaiting review"
              onClick={() => {
                go("payments");
                setFilter("pending_review");
              }}
            />
            <Stat
              label="Searches today"
              value={overview.searches_today}
              detail="Since midnight IST"
              onClick={() => go("history")}
            />
            <Stat
              label="Blocked users"
              value={overview.blocked}
              detail="Accounts without search access"
              onClick={() => {
                go("users");
                setFilter("blocked");
              }}
            />
          </div>
          <div className="overview-grid">
            <section className="panel">
              <div className="section-head">
                <div>
                  <h2>Payments to review</h2>
                  <p>Confirm the bank receipt before approval.</p>
                </div>
                <button className="text-action" onClick={() => go("payments")}>
                  View all <ArrowRight size={14} />
                </button>
              </div>
              {orders.items.length === 0 ? (
                <Empty
                  title="No payments waiting"
                  description="New requests will appear here."
                />
              ) : (
                <div className="list">
                  {orders.items.map((o) => (
                    <button
                      className="list-row"
                      key={o.id}
                      onClick={() => go("payments")}
                    >
                      <div className="list-icon">
                        <CreditCard size={16} />
                      </div>
                      <div className="grow">
                        <div>
                          {o.plan} · {inr(o.amount_paise / 100)}
                        </div>
                        <small>
                          {o.username ? "@" + o.username : "User " + o.user_id}{" "}
                          · {ist(o.created_at)}
                        </small>
                      </div>
                      <Badge text="Pending review" />
                      <ChevronRight size={15} />
                    </button>
                  ))}
                </div>
              )}
            </section>
            <section className="panel">
              <div className="section-head">
                <div>
                  <h2>Plans in use</h2>
                  <p>Active accounts by plan.</p>
                </div>
                <button className="text-action" onClick={() => go("plans")}>
                  Manage <ArrowRight size={14} />
                </button>
              </div>
              <div className="list">
                {plans.filter((p) => (p.users || 0) > 0).length ? (
                  plans
                    .filter((p) => (p.users || 0) > 0)
                    .map((p) => (
                      <div className="list-row" key={p.name}>
                        <div className="plan-dot" />
                        <div className="grow">{p.name}</div>
                        <span className="muted">
                          {p.users} {p.users === 1 ? "user" : "users"}
                        </span>
                      </div>
                    ))
                ) : (
                  <Empty
                    title="No active plans"
                    description="Assigned plans will appear here."
                  />
                )}
              </div>
            </section>
          </div>
        </>
      )}
    </>
  );
}

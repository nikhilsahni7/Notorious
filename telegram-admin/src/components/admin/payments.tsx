import { useAdmin } from "./controller";
import { inr, ist } from "@/lib/api";
import { Badge, Empty, Pager, orderLabels } from "./shared";

export function PaymentsPanel() {
  const {
    tab,
    filter,
    setPage,
    setFilter,
    orders,
    loading,
    page,
    orderAction,
    setOrderInput,
    setOrderEditor,
  } = useAdmin();
  return (
    <>
      {tab === "payments" && (
        <section className="panel">
          <div className="toolbar">
            <div>
              <h2>Payment requests</h2>
              <p>Verify the reference, amount and recipient independently.</p>
            </div>
            <select
              aria-label="Filter payments"
              value={filter}
              onChange={(e) => {
                setPage(0);
                setFilter(e.target.value);
              }}
            >
              <option value="">All statuses</option>
              <option value="pending_review">Pending review</option>
              <option value="awaiting_reference">Awaiting reference</option>
              <option value="approved">Approved</option>
              <option value="rejected">Rejected</option>
            </select>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Request</th>
                  <th>User</th>
                  <th>Plan</th>
                  <th>Reference</th>
                  <th>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {orders.items.map((o) => (
                  <tr key={o.id}>
                    <td>
                      #{o.id}
                      <small>{ist(o.created_at)}</small>
                    </td>
                    <td>{o.username ? "@" + o.username : o.user_id}</td>
                    <td>
                      {o.plan}
                      <small>
                        {inr(o.amount_paise / 100)} · {o.daily_limit}/day
                      </small>
                    </td>
                    <td className="mono">{o.reference || "—"}</td>
                    <td>
                      <Badge
                        text={
                          o.reviewing && o.status === "pending_review"
                            ? "Review in progress"
                            : orderLabels[o.status] || o.status
                        }
                      />
                    </td>
                    <td>
                      {o.status === "pending_review" && (
                        <div className="actions">
                          <button
                            className="text-action"
                            onClick={() => orderAction(o, "review")}
                            disabled={o.reviewing}
                          >
                            Review
                          </button>
                          <button
                            className="text-action"
                            onClick={() => orderAction(o, "approve")}
                          >
                            {o.current_active ? "Replace" : "Approve"}
                          </button>
                          <button
                            className="text-action danger-text"
                            onClick={() => {
                              setOrderInput("");
                              setOrderEditor({ order: o, action: "reject" });
                            }}
                          >
                            Reject
                          </button>
                          <button
                            className="text-action"
                            onClick={() => {
                              setOrderInput("");
                              setOrderEditor({ order: o, action: "plan" });
                            }}
                          >
                            Change plan
                          </button>
                        </div>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!loading && orders.items.length === 0 && (
              <Empty
                title="No requests found"
                description="Requests will appear here when customers choose a plan."
              />
            )}
          </div>
          <Pager page={page} more={orders.has_more} onChange={setPage} />
        </section>
      )}
    </>
  );
}

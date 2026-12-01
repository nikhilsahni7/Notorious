import { useAdmin } from "./controller";
import { inr } from "@/lib/api";
import { Badge, Empty } from "./shared";

export function PlansPanel() {
  const { tab, plans, loading, setOldPlan, setPlanForm } = useAdmin();
  return (
    <>
      {tab === "plans" && (
        <section className="panel">
          <div className="section-head">
            <div>
              <h2>All plans</h2>
              <p>
                Changes to plan terms do not alter existing orders or
                allowances.
              </p>
            </div>
            <span className="muted">{plans.length} plans</span>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Plan</th>
                  <th>Price</th>
                  <th>Searches / day</th>
                  <th>Validity</th>
                  <th>Active users</th>
                  <th>Status</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {plans.map((p) => (
                  <tr key={p.name}>
                    <td>{p.name}</td>
                    <td>{inr(p.price_inr)}</td>
                    <td>{p.daily_limit.toLocaleString("en-IN")}</td>
                    <td>{p.days} days</td>
                    <td>{p.users || 0}</td>
                    <td>
                      <Badge text={p.active ? "Active" : "Inactive"} />
                    </td>
                    <td>
                      <button
                        className="text-action"
                        onClick={() => {
                          setOldPlan(p.name);
                          setPlanForm({ ...p });
                        }}
                      >
                        Edit
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!loading && plans.length === 0 && (
              <Empty
                title="No plans yet"
                description="Create a plan to offer paid access."
              />
            )}
          </div>
        </section>
      )}
    </>
  );
}

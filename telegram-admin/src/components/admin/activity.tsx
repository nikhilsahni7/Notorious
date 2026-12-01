import { useAdmin } from "./controller";
import { ist } from "@/lib/api";
import { Empty, Pager } from "./shared";

export function ActivityPanel() {
  const { tab, audit, loading, page, setPage } = useAdmin();
  return (
    <>
      {tab === "activity" && (
        <section className="panel">
          <div className="section-head">
            <div>
              <h2>Admin activity</h2>
              <p>Actions performed through this panel.</p>
            </div>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>When</th>
                  <th>Administrator</th>
                  <th>Action</th>
                  <th>Target</th>
                  <th>Details</th>
                </tr>
              </thead>
              <tbody>
                {audit.items.map((a, i) => (
                  <tr key={a.created_at + a.admin_id + i}>
                    <td>{ist(a.created_at)}</td>
                    <td>{a.admin_id}</td>
                    <td>{a.action.replaceAll("_", " ")}</td>
                    <td>{a.target || "—"}</td>
                    <td>{a.detail || "—"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!loading && audit.items.length === 0 && (
              <Empty
                title="No activity yet"
                description="Administrative actions will be recorded here."
              />
            )}
          </div>
          <Pager page={page} more={audit.has_more} onChange={setPage} />
        </section>
      )}
    </>
  );
}

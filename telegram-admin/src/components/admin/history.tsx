import { useAdmin } from "./controller";
import { Search as SearchIcon } from "lucide-react";
import { api, ist } from "@/lib/api";
import { Badge, Empty, Pager, errText } from "./shared";
import type { Result } from "./controller";

export function HistoryPanel() {
  const {
    tab,
    input,
    setPage,
    setSearch,
    setInput,
    history,
    loading,
    setResult,
    setError,
    page,
  } = useAdmin();
  return (
    <>
      {tab === "history" && (
        <section className="panel">
          <div className="toolbar">
            <form
              onSubmit={(e) => {
                e.preventDefault();
                setPage(0);
                setSearch(input);
              }}
              className="search"
            >
              <SearchIcon size={16} />
              <input
                value={input}
                inputMode="numeric"
                onChange={(e) => setInput(e.target.value)}
                placeholder="Filter by Telegram user ID"
              />
              <button>Filter</button>
            </form>
            <span className="muted">Newest first · Times in IST</span>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Time</th>
                  <th>User</th>
                  <th>Search</th>
                  <th>Outcome</th>
                  <th>Results shown</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {history.items.map((h) => (
                  <tr key={h.id}>
                    <td>{ist(h.created_at)}</td>
                    <td>
                      {h.username ? "@" + h.username : h.user_id}
                      <small>{h.user_id}</small>
                    </td>
                    <td>
                      {h.query}
                      <small>
                        {h.kind === "master_id"
                          ? "Document number"
                          : h.kind === "auto"
                            ? "Phone / document"
                            : h.kind}
                      </small>
                    </td>
                    <td>
                      <Badge
                        text={
                          h.outcome === "no_results"
                            ? "No results"
                            : h.outcome === "success"
                              ? "Completed"
                              : h.outcome || "In progress"
                        }
                      />
                    </td>
                    <td>
                      {h.result_count === null
                        ? "Not recorded"
                        : h.result_count}
                    </td>
                    <td>
                      <button
                        className="text-action"
                        disabled={!h.report_available}
                        title={
                          h.report_available
                            ? "View retained result"
                            : "Result has expired or was not retained"
                        }
                        onClick={async () => {
                          try {
                            setResult(
                              await api<Result>(`history/${h.id}/result`),
                            );
                          } catch (e) {
                            setError(errText(e));
                          }
                        }}
                      >
                        View result
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!loading && history.items.length === 0 && (
              <Empty
                title="No searches found"
                description="Searches will appear here as users use the bot."
              />
            )}
          </div>
          <div className="table-note">
            New results are kept encrypted for the configured retention period.
            Older results may be unavailable. History views are audited.
          </div>
          <Pager page={page} more={history.has_more} onChange={setPage} />
        </section>
      )}
    </>
  );
}

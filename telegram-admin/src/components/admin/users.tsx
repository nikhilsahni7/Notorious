import { useAdmin } from "./controller";
import { Search as SearchIcon, ChevronRight } from "lucide-react";
import { api, ist, type Plan } from "@/lib/api";
import {
  Badge,
  Empty,
  Pager,
  displayName,
  userStatus,
  errText,
} from "./shared";

export function UsersPanel() {
  const {
    tab,
    users,
    setPage,
    setSearch,
    input,
    setInput,
    filter,
    setFilter,
    setSelected,
    setAssignment,
    setPlans,
    setError,
    loading,
    page,
  } = useAdmin();
  return (
    <>
      {tab === "users" && (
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
                onChange={(e) => setInput(e.target.value)}
                placeholder="Name, ID, contact or payment reference"
              />
              <button>Search</button>
            </form>
            <select
              aria-label="Filter users"
              value={filter}
              onChange={(e) => {
                setPage(0);
                setFilter(e.target.value);
              }}
            >
              <option value="">All users</option>
              <option value="active">Active</option>
              <option value="inactive">No active plan</option>
              <option value="blocked">Blocked</option>
            </select>
          </div>
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>User</th>
                  <th>Status</th>
                  <th>Plan</th>
                  <th>Today</th>
                  <th>Expires</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {users.items.map((u) => (
                  <tr key={u.id}>
                    <td>
                      <button
                        className="table-link"
                        onClick={() => {
                          setSelected(u);
                          setAssignment("");
                          api<{ items: Plan[] }>("plans")
                            .then((x) => setPlans(x.items))
                            .catch((e) => setError(errText(e)));
                        }}
                      >
                        {displayName(u)}
                        <small>
                          {u.username ? "@" + u.username + " · " : ""}
                          {u.id}
                        </small>
                      </button>
                    </td>
                    <td>
                      <Badge text={userStatus(u)} />
                    </td>
                    <td>{u.plan}</td>
                    <td>
                      {u.used_today} / {u.daily_limit}
                    </td>
                    <td>{ist(u.expires_at)}</td>
                    <td>
                      <button
                        className="icon-btn"
                        aria-label={"Open user " + u.id}
                        onClick={() => {
                          setSelected(u);
                          api<{ items: Plan[] }>("plans")
                            .then((x) => setPlans(x.items))
                            .catch((e) => setError(errText(e)));
                        }}
                      >
                        <ChevronRight size={16} />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!loading && users.items.length === 0 && (
              <Empty
                title="No users found"
                description="Try a different search or filter."
              />
            )}
          </div>
          <Pager page={page} more={users.has_more} onChange={setPage} />
        </section>
      )}
    </>
  );
}

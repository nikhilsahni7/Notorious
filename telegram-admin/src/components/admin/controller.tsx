"use client";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  Activity,
  CreditCard,
  FileClock,
  LayoutDashboard,
  Settings2,
  Users,
} from "lucide-react";
import {
  api,
  type Audit,
  type Order,
  type Overview,
  type Page,
  type Plan,
  type Search,
  type User,
} from "@/lib/api";
import { errText } from "./shared";

export type Tab =
  | "overview"
  | "users"
  | "plans"
  | "payments"
  | "history"
  | "activity";
export type Result = {
  hits: { hits: { _source: Record<string, string | number | null> }[] };
};
type Dialog = {
  title: string;
  body: string;
  confirm: string;
  run: () => Promise<void>;
} | null;
export const nav: { id: Tab; label: string; icon: typeof Users }[] = [
  { id: "overview", label: "Overview", icon: LayoutDashboard },
  { id: "users", label: "Users", icon: Users },
  { id: "plans", label: "Plans", icon: Settings2 },
  { id: "payments", label: "Payments", icon: CreditCard },
  { id: "history", label: "Search history", icon: FileClock },
  { id: "activity", label: "Activity log", icon: Activity },
];
export function useAdminController() {
  const requestVersion = useRef(0);
  const lastPending = useRef<number | null>(null);
  const [session, setSession] = useState<string | null>(null);
  const [checking, setChecking] = useState(true);
  const [tab, setTab] = useState<Tab>("overview");
  const [mobile, setMobile] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [toast, setToast] = useState("");
  const [overview, setOverview] = useState<Overview | null>(null);
  const [users, setUsers] = useState<Page<User>>({
    items: [],
    has_more: false,
  });
  const [plans, setPlans] = useState<Plan[]>([]);
  const [orders, setOrders] = useState<Page<Order>>({
    items: [],
    has_more: false,
  });
  const [history, setHistory] = useState<Page<Search>>({
    items: [],
    has_more: false,
  });
  const [audit, setAudit] = useState<Page<Audit>>({
    items: [],
    has_more: false,
  });
  const [page, setPage] = useState(0);
  const [filter, setFilter] = useState("");
  const [search, setSearch] = useState("");
  const [input, setInput] = useState("");
  const [selected, setSelected] = useState<User | null>(null);
  const [result, setResult] = useState<Result | null>(null);
  const [planForm, setPlanForm] = useState<Plan | null>(null);
  const [oldPlan, setOldPlan] = useState("");
  const [assignment, setAssignment] = useState("");
  const [dailyLimit, setDailyLimit] = useState(0);
  const [custom, setCustom] = useState({
    plan: "Custom",
    daily_limit: 100,
    days: 30,
  });
  const [orderEditor, setOrderEditor] = useState<{
    order: Order;
    action: "reject" | "plan";
  } | null>(null);
  const [orderInput, setOrderInput] = useState("");
  const [dialog, setDialog] = useState<Dialog>(null);
  const [dialogError, setDialogError] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api<{ admin_id: string }>("session")
      .then((x) => setSession(x.admin_id))
      .catch(() => setSession(null))
      .finally(() => setChecking(false));
  }, []);
  const load = useCallback(async () => {
    if (!session) return;
    const version = ++requestVersion.current;
    setLoading(true);
    setError("");
    try {
      const common = `limit=25&offset=${page * 25}`;
      if (tab === "overview") {
        const [o, p, pl] = await Promise.all([
          api<Overview>("overview"),
          api<Page<Order>>("orders?status=pending_review&limit=5"),
          api<{ items: Plan[] }>("plans"),
        ]);
        if (version === requestVersion.current) {
          setOverview(o);
          setOrders(p);
          setPlans(pl.items);
        }
      }
      if (tab === "users") {
        const q = new URLSearchParams({
          limit: "25",
          offset: String(page * 25),
          q: search,
          status: filter,
        });
        {
          const data = await api<Page<User>>("users?" + q);
          if (version === requestVersion.current) setUsers(data);
        }
      }
      if (tab === "plans") {
        const data = await api<{ items: Plan[] }>("plans");
        if (version === requestVersion.current) setPlans(data.items);
      }
      if (tab === "payments") {
        const [o, p] = await Promise.all([
          api<Page<Order>>(
            `orders?${common}&status=${encodeURIComponent(filter)}`,
          ),
          api<{ items: Plan[] }>("plans"),
        ]);
        if (version === requestVersion.current) {
          setOrders(o);
          setPlans(p.items);
        }
      }
      if (tab === "history") {
        const data = await api<Page<Search>>(
          `history?${common}&user_id=${encodeURIComponent(search)}`,
        );
        if (version === requestVersion.current) setHistory(data);
      }
      if (tab === "activity") {
        const data = await api<Page<Audit>>(`audit?${common}`);
        if (version === requestVersion.current) setAudit(data);
      }
    } catch (e) {
      if (version === requestVersion.current) {
        const m = errText(e);
        if (
          m.includes("session has expired") ||
          m.includes("Sign in to continue")
        )
          setSession(null);
        else setError(m);
      }
    } finally {
      if (version === requestVersion.current) setLoading(false);
    }
  }, [session, tab, page, filter, search]);
  useEffect(() => {
    const versionRef = requestVersion;
    const t = setTimeout(() => void load(), 0);
    return () => {
      clearTimeout(t);
      versionRef.current++;
    };
  }, [load]);
  useEffect(() => {
    if (!toast) return;
    const t = setTimeout(() => setToast(""), 5000);
    return () => clearTimeout(t);
  }, [toast]);
  useEffect(() => {
    if (!session) {
      lastPending.current = null;
      return;
    }
    let active = true;
    async function checkPayments() {
      try {
        const current = await api<Overview>("overview");
        if (!active) return;
        if (
          lastPending.current !== null &&
          current.pending_orders > lastPending.current
        )
          setToast(
            "New payment request awaiting review. Open Payments to check it.",
          );
        lastPending.current = current.pending_orders;
        setOverview(current);
      } catch {
        /* The existing refresh control can retry when the connection returns. */
      }
    }
    void checkPayments();
    const timer = setInterval(() => void checkPayments(), 30000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [session]);
  function go(t: Tab) {
    setTab(t);
    setPage(0);
    setFilter("");
    setSearch("");
    setInput("");
    setSelected(null);
    setMobile(false);
    setError("");
  }
  async function refreshUser(id: string) {
    const u = await api<User>("users/" + encodeURIComponent(id));
    setSelected(u);
  }
  async function mutate(path: string, body: unknown, method = "POST") {
    const r = await api<{ ok: boolean; notification_sent?: boolean }>(path, {
      method,
      body: JSON.stringify(body),
    });
    setToast(
      r.notification_sent === false
        ? "Saved, but the Telegram notification could not be delivered."
        : "Changes saved.",
    );
    await load();
    return r;
  }
  async function confirm() {
    if (!dialog) return;
    setBusy(true);
    setDialogError("");
    try {
      await dialog.run();
      setDialog(null);
    } catch (e) {
      setDialogError(errText(e));
    } finally {
      setBusy(false);
    }
  }
  function openDialog(value: Exclude<Dialog, null>) {
    setDialogError("");
    setDialog(value);
  }
  function askUser(u: User, action: "block" | "unblock" | "reset") {
    const verbs = {
      block: [
        "Block this user?",
        "They will no longer be able to search.",
        "Block user",
      ],
      unblock: [
        "Unblock this user?",
        "Their current plan or trial rules will apply.",
        "Unblock user",
      ],
      reset: [
        "Reset today’s allowance?",
        "Search history is kept. This grants the remaining daily allowance again.",
        "Reset allowance",
      ],
    } as const;
    const [title, body, button] = verbs[action];
    openDialog({
      title,
      body,
      confirm: button,
      run: async () => {
        await mutate(`users/${u.id}/${action}`, {});
        await refreshUser(u.id);
      },
    });
  }
  function orderAction(
    o: Order,
    action: "review" | "approve" | "reject" | "plan",
    extra: Record<string, unknown> = {},
  ) {
    const titles = {
      review: "Start payment review?",
      approve: o.current_active
        ? "Replace the active plan?"
        : "Approve this payment?",
      reject: "Reject this request?",
      plan: "Correct this request’s plan?",
    };
    const body =
      action === "approve"
        ? o.current_active
          ? `The ${o.plan} plan starts immediately and replaces ${o.current_plan}. Today’s usage carries over. Verify the bank payment and reference first.`
          : "The plan starts immediately. Verify the bank payment and reference first."
        : action === "review"
          ? "The customer can no longer edit the reference while review is in progress."
          : action === "reject"
            ? "The customer will be notified and no access will be granted."
            : "The plan terms on this pending order will change; verify the payment before approval.";
    openDialog({
      title: titles[action],
      body,
      confirm:
        action === "approve"
          ? "Confirm approval"
          : action === "review"
            ? "Start review"
            : action === "reject"
              ? "Reject request"
              : "Update plan",
      run: async () => {
        await mutate(`orders/${o.id}/${action}`, {
          reference: o.reference,
          plan: o.plan,
          amount_paise: o.amount_paise,
          daily_limit: o.daily_limit,
          days: o.days,
          replace: o.current_active,
          current_plan: o.current_plan,
          current_expires_at: o.current_expires_at,
          ...extra,
        });
      },
    });
  }
  const activeTab = useMemo(() => nav.find((n) => n.id === tab), [tab]);
  return {
    requestVersion,
    lastPending,
    session,
    setSession,
    checking,
    tab,
    setTab,
    mobile,
    setMobile,
    loading,
    error,
    setError,
    toast,
    overview,
    users,
    plans,
    setPlans,
    orders,
    history,
    audit,
    page,
    setPage,
    filter,
    setFilter,
    search,
    setSearch,
    input,
    setInput,
    selected,
    setSelected,
    result,
    setResult,
    planForm,
    setPlanForm,
    oldPlan,
    setOldPlan,
    assignment,
    setAssignment,
    dailyLimit,
    setDailyLimit,
    custom,
    setCustom,
    orderEditor,
    setOrderEditor,
    orderInput,
    setOrderInput,
    dialog,
    setDialog,
    dialogError,
    setDialogError,
    busy,
    load,
    go,
    refreshUser,
    mutate,
    confirm,
    openDialog,
    askUser,
    orderAction,
    activeTab,
  };
}

export const AdminContext = createContext<ReturnType<
  typeof useAdminController
> | null>(null);
export function useAdmin() {
  const context = useContext(AdminContext);
  if (!context) throw new Error("Admin context missing");
  return context;
}

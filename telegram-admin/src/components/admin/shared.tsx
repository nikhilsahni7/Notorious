import { ArrowLeft, ArrowRight, ClipboardList } from "lucide-react";
import type { User } from "@/lib/api";

export const orderLabels: Record<string, string> = {
  awaiting_reference: "Awaiting reference",
  pending_review: "Pending review",
  approved: "Approved",
  rejected: "Rejected",
};
export const displayName = (u: User) =>
  [u.first_name, u.last_name].filter(Boolean).join(" ") ||
  (u.username ? "@" + u.username : "Telegram user");
export const userStatus = (u: User) =>
  u.blocked ? "Blocked" : u.active ? "Active" : "No active plan";
export const errText = (e: unknown) =>
  e instanceof Error ? e.message : "Something went wrong. Please try again.";

export function Stat({
  label,
  value,
  detail,
  onClick,
}: {
  label: string;
  value: number;
  detail: string;
  onClick: () => void;
}) {
  return (
    <button className="stat" onClick={onClick}>
      <span>{label}</span>
      <strong>{value.toLocaleString("en-IN")}</strong>
      <small>{detail}</small>
    </button>
  );
}
export function Badge({ text }: { text: string }) {
  const v = text.toLowerCase();
  const variant =
    (v.includes("active") && !v.includes("no active")) || v === "approved"
      ? "good"
      : v.includes("block") || v.includes("reject")
        ? "bad"
        : v.includes("pending") || v.includes("awaiting")
          ? "warning"
          : "neutral";
  return <span className={"badge " + variant}>{text}</span>;
}
export function Empty({
  title,
  description,
}: {
  title: string;
  description: string;
}) {
  return (
    <div className="empty">
      <ClipboardList size={20} />
      <p>{title}</p>
      <span>{description}</span>
    </div>
  );
}
export function Pager({
  page,
  more,
  onChange,
}: {
  page: number;
  more: boolean;
  onChange: (n: number) => void;
}) {
  return (
    <div className="pager">
      <span>Page {page + 1}</span>
      <div>
        <button
          className="icon-btn"
          aria-label="Previous page"
          disabled={page === 0}
          onClick={() => onChange(page - 1)}
        >
          <ArrowLeft size={16} />
        </button>
        <button
          className="icon-btn"
          aria-label="Next page"
          disabled={!more}
          onClick={() => onChange(page + 1)}
        >
          <ArrowRight size={16} />
        </button>
      </div>
    </div>
  );
}

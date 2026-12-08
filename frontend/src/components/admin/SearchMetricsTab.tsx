"use client";

import { apiRequest } from "@/lib/api-client";
import { Activity, RefreshCw, Search } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

interface Metric {
  account_id: string | null;
  account_name: string | null;
  account_email: string | null;
  started_at: string;
  query: string | null;
  search_type: string;
  field_names: string[];
  request_kind: string;
  server_version: string;
  outcome: string;
  failure_category: string | null;
  http_status: number;
  first_response_ms: number;
  opensearch_ms: number | null;
  completion_ms: number | null;
  result_count: number | null;
  partial: boolean;
}

const time = (value: number | null) => value === null ? "—" : value < 1000 ? `${value} ms` : `${(value / 1000).toFixed(2)} s`;

export function SearchMetricsTab({ token }: { token: string }) {
  const [rows, setRows] = useState<Metric[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(false);
  const [before, setBefore] = useState<string | null>(null);
  const load = useCallback(async (cursor?: string) => {
    setLoading(true);
    setError(false);
    try {
      const params = cursor ? `?before=${encodeURIComponent(cursor)}` : "";
      const data = await apiRequest<{ metrics: Metric[] }>(`/api/admin/search-metrics${params}`, { token });
      setRows(data.metrics);
      setBefore(cursor ?? null);
    } catch {
      setError(true);
    } finally {
      setLoading(false);
    }
  }, [token]);

  useEffect(() => { void load(); }, [load]);

  return <section className="space-y-5 text-slate-100">
    <div className="flex flex-wrap items-start justify-between gap-4">
      <div className="flex items-start gap-3">
        <span className="grid h-10 w-10 place-items-center rounded-xl border border-sky-700/50 bg-sky-500/10 text-sky-300"><Activity size={19}/></span>
        <div><h2 className="text-lg font-semibold text-white">Search metrics</h2><p className="mt-1 text-sm text-slate-400">Recent search attempts and linked-search completion times</p></div>
      </div>
      <button onClick={() => void load()} disabled={loading} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-slate-600 px-3 text-sm text-slate-200 hover:bg-white/5 disabled:opacity-50"><RefreshCw size={15}/> Refresh</button>
    </div>
    <div className="rounded-xl border border-sky-900/60 bg-[#0a1c38] px-4 py-3 text-sm text-slate-300">First response measures the initial API response. Completion measures the full linked search. Search queries and metrics are retained for two months.</div>
    {error ? <div role="status" className="rounded-xl border border-slate-700 bg-[#0a1c38] p-5 text-sm text-slate-300">Couldn’t load metrics. <button onClick={() => void load(before ?? undefined)} className="text-sky-300 underline">Try again</button></div> :
      loading ? <div role="status" className="p-8 text-sm text-slate-400">Loading search metrics…</div> :
      rows.length === 0 ? <div className="flex items-center gap-3 rounded-xl border border-slate-700 bg-[#0a1c38] p-6 text-sm text-slate-300"><Search size={18}/> No search metrics in this page yet.</div> :
      <div className="overflow-x-auto rounded-xl border border-sky-900/60 bg-[#081a35]">
        <table className="w-full min-w-[1080px] text-left text-sm">
          <thead className="bg-[#102b48] text-xs text-slate-300"><tr>{["Time (IST)","Account","Search query","Search fields","Status","First response","Completed","OpenSearch","Results","Version"].map(label => <th key={label} className="px-4 py-3 font-medium">{label}</th>)}</tr></thead>
          <tbody className="divide-y divide-slate-800">{rows.map((row, index) => <tr key={`${row.started_at}-${index}`} className="hover:bg-white/[0.03]">
            <td className="whitespace-nowrap px-4 py-3 text-slate-300">{new Date(row.started_at).toLocaleString("en-IN",{timeZone:"Asia/Kolkata",day:"2-digit",month:"short",hour:"2-digit",minute:"2-digit",second:"2-digit"})}</td>
            <td className="max-w-[14rem] px-4 py-3"><span className="block truncate text-slate-100">{row.account_name || "Unknown account"}</span><span className="block truncate text-xs text-slate-400">{row.account_email || row.account_id || "Unavailable"}</span></td>
            <td className="max-w-[20rem] min-w-[12rem] whitespace-pre-wrap break-words px-4 py-3 text-slate-100">{row.query || "Unavailable"}</td>
            <td className="px-4 py-3"><span className="text-white">{row.field_names.join(" + ") || "Unspecified"}</span><span className="mt-1 block text-xs text-slate-400">{row.request_kind === "refine" ? "Refinement" : row.search_type.replaceAll("_"," ")}</span></td>
            <td className="px-4 py-3"><span className={`rounded-full px-2 py-1 text-xs ${row.outcome === "complete" ? "bg-emerald-400/10 text-emerald-300" : row.outcome === "partial" ? "bg-sky-400/10 text-sky-300" : "bg-amber-400/10 text-amber-200"}`}>{row.outcome}</span>{row.failure_category && <span className="mt-1 block text-xs text-slate-400">{row.failure_category.replaceAll("_"," ")}</span>}</td>
            <td className="px-4 py-3 tabular-nums">{time(row.first_response_ms)}</td><td className="px-4 py-3 tabular-nums">{time(row.completion_ms)}</td><td className="px-4 py-3 tabular-nums text-slate-300">{time(row.opensearch_ms)}</td><td className="px-4 py-3 tabular-nums">{row.result_count?.toLocaleString() ?? "—"}</td><td className="px-4 py-3 font-mono text-xs text-slate-400">{row.server_version.slice(0,7)}</td>
          </tr>)}</tbody>
        </table>
      </div>}
    <div className="flex items-center justify-between gap-3 text-sm text-slate-400"><span>{rows.length} attempts shown</span><div className="flex gap-2">{before && <button onClick={() => void load()} className="rounded-lg border border-slate-700 px-3 py-2 hover:bg-white/5">Latest</button>}{rows.length === 100 && <button onClick={() => void load(rows[rows.length-1].started_at)} className="rounded-lg border border-slate-700 px-3 py-2 hover:bg-white/5">Older</button>}</div></div>
  </section>;
}

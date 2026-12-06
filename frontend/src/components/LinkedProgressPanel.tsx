import { Check, CircleDashed, Layers, LoaderCircle, RotateCcw } from "lucide-react";
import type { LinkedProgress } from "@/services/search.service";

export const groupNames = ["Direct matches", "Related records 1 · Master ID", "Related records 2 · Linked phone", "Related records 3 · Linked master ID", "Related records · Exact details"];
const steps = ["Direct matches", "Master IDs", "Linked phones", "Linked master IDs", "Exact details"];

interface Props {
  progress?: LinkedProgress;
  interrupted?: boolean;
  page?: number;
  onRetry?: () => void;
}

export function LinkedProgressPanel({ progress, interrupted, page, onRetry }: Props) {
  const paused = progress?.state === "paused";
  const complete = progress?.state === "complete";
  const stopped = interrupted || progress?.state === "failed";
  const title = stopped ? "Search interrupted" : paused ? "Linked search paused" : complete ? "Linked search complete" :
    progress && progress.stage > 0 ? "Checking linked records" : "Looking for direct matches";
  const subtitle = stopped ? (page && page > 1 ? `Page ${page} hasn’t loaded. Your current page is still available.` : "The search ended before all matches could be confirmed. Try again to check this search.") :
    paused ? "Your confirmed matches are ready. Continue from the last batch to check for more." :
    complete ? null : progress ? "You can browse confirmed matches while the search continues." : "Checking the mobile and alternate number fields.";
  return <section aria-label="Search progress" className="mb-3 rounded-xl border border-sky-800/60 bg-[#0a1c38] px-4 py-4 md:px-5">
    <div className="flex flex-wrap items-center gap-3">
      <div className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-sky-400/10 text-sky-300">
        {complete ? <Check size={18}/> : stopped || paused ? <Layers size={18}/> : <LoaderCircle size={18} className="motion-safe:animate-spin"/>}
      </div>
      <div role="status" className="min-w-0 flex-1">
        <h3 className="text-sm font-semibold text-white">{title}</h3>
        {subtitle && <p className="mt-1 text-sm text-slate-300">{subtitle}</p>}
      </div>
      {onRetry && <button type="button" onClick={onRetry} className="flex min-h-10 items-center gap-2 rounded-lg border border-sky-700 px-3 text-sm text-sky-200 hover:bg-sky-900/60"><RotateCcw size={14}/>{paused && !stopped ? "Continue search" : "Try again"}</button>}
    </div>
    {progress && <ol className="mt-4 grid grid-cols-2 gap-2 border-t border-sky-900/60 pt-3 md:grid-cols-4">
      {steps.slice(0, progress.stage === 4 ? 5 : 4).map((name, i) => {
        const count = progress.counts[i] || 0;
        const active = i === progress.stage && !complete && !paused && !stopped;
        const done = i < progress.stage || complete;
        const Icon = done ? Check : active ? LoaderCircle : CircleDashed;
        return <li key={name} className={`flex items-center gap-2 text-xs ${active ? "text-sky-300" : done ? "text-slate-200" : "text-slate-400"}`}>
          <Icon aria-hidden size={14} className={active ? "motion-safe:animate-spin" : ""}/>
          <span>{name}</span>{(done || count > 0) && <span className="font-mono tabular-nums text-slate-400">{count.toLocaleString()}</span>}
        </li>;
      })}
    </ol>}
  </section>;
}

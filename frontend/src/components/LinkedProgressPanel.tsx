import { Check, CircleCheck, CirclePause, CircleAlert, Radar, RotateCcw } from "lucide-react";
import type { LinkedProgress } from "@/services/search.service";

import { linkedStages } from "./linkedStages";

interface Props {
  progress?: LinkedProgress;
  interrupted?: boolean;
  expired?: boolean;
  page?: number;
  onRetry?: () => void;
}

export function LinkedProgressPanel({ progress, interrupted, expired, page, onRetry }: Props) {
  const paused = progress?.state === "paused";
  const complete = progress?.state === "complete";
  const stopped = interrupted || progress?.state === "failed";
  const title = expired ? "Saved search results" : stopped ? "Search interrupted" : paused ? "Linked search paused" : complete ? "Linked search complete" :
    linkedStages[progress?.stage ?? 0]?.title ?? "Checking linked records";
  const subtitle = expired ? "These saved results are available. Search again to continue or see updated results." : stopped ? (page && page > 1 ? `Page ${page} hasn’t loaded. Your current page is still available.` : "The search ended before all matches could be confirmed. Try again to check this search.") :
    paused ? "Your confirmed matches are ready. Continue from the last batch to check for more." :
    complete ? null : progress ? "You can browse the matches found so far." : "Checking the mobile and alternate number fields.";
  const StatusIcon = stopped ? CircleAlert : paused ? CirclePause : complete ? CircleCheck : Radar;
  return <section aria-label="Search progress" className="mb-3 rounded-xl border border-sky-800/60 bg-[#0a1c38] px-4 py-4 md:px-5">
    <div className="flex flex-wrap items-center gap-3">
      <div className="grid h-9 w-9 shrink-0 place-items-center rounded-xl border border-sky-800/70 bg-[#102b46] text-sky-200">
        <StatusIcon aria-hidden size={19} strokeWidth={1.7}/>
      </div>
      <div role="status" className="min-w-0 flex-1">
        <h3 className="text-base font-semibold text-white">{title}</h3>
        {subtitle && <p className="mt-1 text-sm text-slate-300">{subtitle}</p>}
      </div>
      {progress && <div className="flex items-baseline gap-2 rounded-lg border border-sky-800/60 bg-[#08192e] px-3 py-1.5">
        <span className="text-base font-semibold tabular-nums text-cyan-200">{progress.counts.reduce((sum, count) => sum + count, 0).toLocaleString()}</span>
        <span className="text-xs text-slate-300">confirmed</span>
      </div>}
      {onRetry && <button type="button" onClick={onRetry} className="flex min-h-10 items-center gap-2 rounded-lg border border-sky-700 px-3 text-sm text-sky-200 hover:bg-sky-900/60"><RotateCcw size={14}/>{expired ? "Search again" : paused && !stopped ? "Continue search" : "Try again"}</button>}
    </div>
    {(progress || !stopped) && <ol aria-label="Linked search stages" className="mt-4 grid gap-y-3 border-t border-sky-900/60 pt-4 sm:grid-flow-col sm:auto-cols-fr">
      {linkedStages.slice(0, progress?.stage === 4 ? 5 : 4).map(({name, icon: StageIcon}, i, stages) => {
        const stage = progress?.stage ?? 0;
        const count = progress?.counts[i] ?? 0;
        const active = i === stage && !complete && !paused && !stopped && !expired;
        const done = complete || i < stage;
        return <li key={name} aria-current={active ? "step" : undefined} className="flex items-center gap-3 sm:block">
          <div className="flex items-center">
            <span className={`relative isolate grid size-9 shrink-0 place-items-center rounded-xl border ${active ? "border-cyan-300 bg-cyan-950 text-cyan-100" : done ? "border-sky-800 bg-[#102941] text-sky-200" : "border-slate-700 bg-[#0b1b30] text-slate-400"}`}>
              {active && <span aria-hidden className="linked-stage-pulse absolute -inset-px rounded-xl border border-cyan-300"/>}
              <StageIcon aria-hidden size={17} strokeWidth={1.7}/>
              {done && <span aria-hidden className="absolute -bottom-1 -right-1 grid size-3.5 place-items-center rounded-full bg-cyan-300 text-slate-950 ring-2 ring-[#0a1c38]"><Check size={10} strokeWidth={3}/></span>}
            </span>
            {i < stages.length-1 && <span aria-hidden className={`mx-2 hidden h-px flex-1 sm:block ${done ? "bg-sky-700" : "bg-slate-700"}`}/>}
          </div>
          <span className={`flex items-baseline gap-2 text-xs sm:mt-2 ${active || done ? "text-slate-100" : "text-slate-400"}`}>{name}<span className="sr-only">{done ? ", complete" : active ? ", in progress" : ""}</span>
            {(count > 0 || done) && <span className="tabular-nums text-slate-400">{count.toLocaleString()}</span>}
          </span>
        </li>;
      })}
    </ol>}
  </section>;
}

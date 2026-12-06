import { Fragment, useLayoutEffect, useRef } from "react";
import { linkedStages } from "./linkedStages";
import { Person } from "@/types/person";
import { Check, Copy } from "lucide-react";
import { PersonTableRow } from "./PersonTableRow";
import { TableHeader } from "./TableHeader";
import { Button } from "./ui/button";

interface ResultsTableProps {
  results: Person[];
  counts?: number[];
  streamPage?: string;
  searchedPhone?: string;
  copiedIndex: number | null;
  onCopy: (person: Person, index: number) => void;
  onCopyAll?: () => void;
  isCopyingAll?: boolean;
}

export function ResultsTable({
  results, counts, searchedPhone, streamPage,
  copiedIndex,
  onCopy,
  onCopyAll,
  isCopyingAll = false,
}: ResultsTableProps) {
  const rows = useRef<HTMLDivElement>(null);
  const previous = useRef({ page: streamPage, count: results.length });
  useLayoutEffect(() => {
    const before = previous.current;
    previous.current = { page: streamPage, count: results.length };
    if (!streamPage || before.page !== streamPage || before.count >= results.length) return;
    // Animate a small leading edge of the arriving batch. All rows are usable immediately.
    const incoming = rows.current?.querySelectorAll<HTMLElement>("[data-result-row]");
    for (let i = before.count; incoming && i < Math.min(results.length, before.count + 6); i++) {
      incoming[i]?.classList.add("linked-row-arrival");
    }
  }, [streamPage, results.length]);

  return (
    <>
      {onCopyAll && results.length > 0 && (
        <div className="mb-3 flex justify-end">
          <Button
            onClick={onCopyAll}
            disabled={isCopyingAll}
            className="bg-sky-600 hover:bg-sky-700 text-white"
          >
            {isCopyingAll ? (
              <>
                <Check className="h-4 w-4 mr-2" />
                Copied All!
              </>
            ) : (
              <>
                <Copy className="h-4 w-4 mr-2" />
                Copy All Results
              </>
            )}
          </Button>
        </div>
      )}
      {/* Horizontally scrollable table wrapper for desktop */}
      <div className="overflow-x-auto -mx-1 px-1">
        <div className="md:min-w-[1200px]">
          {results[0]?.relation_level === undefined && <TableHeader />}
          <div ref={rows} className="space-y-2">
            {results.map((person, index) => {
              const level = person.relation_level;
              const group = level !== undefined ? linkedStages[level] : undefined;
              const startsGroup = group && (index === 0 || results[index-1].relation_level !== level);
              return <Fragment key={`${person.oid}-${index}`}>
              {startsGroup && <>
                <div className="mt-4 flex items-center gap-3 rounded-lg border border-sky-800/70 bg-[#102740] px-3 py-3 sm:px-4">
                  <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg border border-sky-700/60 bg-[#0b2036] text-cyan-300"><group.icon size={17} aria-hidden/></span>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <h4 className="text-base font-semibold text-white">{group.name}</h4>
                    {counts?.[level!] !== undefined && <span aria-label={`${counts[level!]} records`} className="rounded-full bg-cyan-400/10 px-2 py-0.5 text-xs tabular-nums text-cyan-200">{counts[level!].toLocaleString()}</span>}
                    <p className="w-full text-sm text-slate-300 lg:w-auto lg:border-l lg:border-slate-600 lg:pl-3">{group.detail}</p>
                  </div>
                </div>
                <TableHeader />
              </>}
              <div data-result-row>
              <PersonTableRow
                searchedPhone={level === 0 ? searchedPhone : undefined}
                person={person}
                index={index}
                isCopied={copiedIndex === index}
                onCopy={onCopy}
              />
              </div>
              </Fragment>;
            })}
          </div>
        </div>
      </div>
    </>
  );
}

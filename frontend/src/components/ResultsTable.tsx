import { Fragment } from "react";
import { groupNames } from "./LinkedProgressPanel";
import { Person } from "@/types/person";
import { Check, Copy } from "lucide-react";
import { PersonTableRow } from "./PersonTableRow";
import { TableHeader } from "./TableHeader";
import { Button } from "./ui/button";

interface ResultsTableProps {
  results: Person[];
  copiedIndex: number | null;
  onCopy: (person: Person, index: number) => void;
  onCopyAll?: () => void;
  isCopyingAll?: boolean;
}

export function ResultsTable({
  results,
  copiedIndex,
  onCopy,
  onCopyAll,
  isCopyingAll = false,
}: ResultsTableProps) {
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
        <div className="min-w-[1200px]">
          <TableHeader />
          <div className="space-y-2">
            {results.map((person, index) => (
              <Fragment key={`${person.oid}-${index}`}>
              {person.relation_level !== undefined && (index === 0 || results[index - 1].relation_level !== person.relation_level) &&
                <h4 className="pt-3 pb-1 text-sm font-medium text-sky-200">{groupNames[person.relation_level]}</h4>}
              <PersonTableRow
                person={person}
                index={index}
                isCopied={copiedIndex === index}
                onCopy={onCopy}
              />
              </Fragment>
            ))}
          </div>
        </div>
      </div>
    </>
  );
}

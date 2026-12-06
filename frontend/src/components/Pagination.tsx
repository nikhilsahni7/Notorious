import { Button } from "@/components/ui/button";
import { ChevronLeft, ChevronRight } from "lucide-react";

interface PaginationProps {
  currentPage: number;
  loadingPage?: number | null;
  totalPages: number;
  onPrevPage: () => void;
  onNextPage: () => void;
}

export function Pagination({
  currentPage,
  loadingPage,
  totalPages,
  onPrevPage,
  onNextPage,
}: PaginationProps) {
  if (totalPages <= 1) return null;

  return (
    <div className="flex flex-wrap items-center justify-center gap-3 bg-[#081a35] p-3 rounded-lg">
      <Button
        onClick={onPrevPage}
        disabled={loadingPage != null || currentPage === 1}
        className="bg-sky-500 hover:bg-sky-600 disabled:opacity-50 disabled:cursor-not-allowed text-white"
        size="sm"
      >
        <ChevronLeft className="h-4 w-4 mr-1" />
        Previous
      </Button>
      <span className="text-white font-semibold text-sm px-4">
        {loadingPage ? `Loading page ${loadingPage}…` : `Page ${currentPage} of ${totalPages}`}
      </span>
      <Button
        onClick={onNextPage}
        disabled={loadingPage != null || currentPage === totalPages}
        className="bg-sky-500 hover:bg-sky-600 disabled:opacity-50 disabled:cursor-not-allowed text-white"
        size="sm"
      >
        Next
        <ChevronRight className="h-4 w-4 ml-1" />
      </Button>
    </div>
  );
}

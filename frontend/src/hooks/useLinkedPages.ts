import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "@/lib/api-client";
import { searchService, type LinkedProgress, type SearchResponse } from "@/services/search.service";
import type { Person } from "@/types/person";

type Snapshot = SearchResponse & LinkedProgress;
interface View {
  data: Snapshot;
  page: number;
  interrupted?: boolean;
  expired?: boolean;
}

export function useLinkedPages(token: string | null, size: number) {
  const [view, setView] = useState<View | null>(null);
  const [pending, setPending] = useState<number | null>(null);
  const active = useRef<View | null>(null);
  const request = useRef<AbortController | null>(null);
  const release = useRef<Promise<void>>(Promise.resolve());
  const pages = useRef(new Map<number, Person[]>());

  const display = useCallback((next: View | null) => {
    active.current = next;
    setView(next);
  }, []);

  const clear = useCallback((reason?: "reset" | "replaced") => {
    const session = active.current?.data;
    if (reason && token && session && (session.state === "running" || session.state === "paused")) {
      const previous = release.current;
      release.current = previous.then(() => searchService.discardLinked(
        session.search_id, token, reason, AbortSignal.timeout(3000)
      )).catch(() => {});
    }
    request.current?.abort();
    pages.current.clear();
    display(null);
    setPending(null);
    return release.current;
  }, [display, token]);

  const remember = useCallback((data: Snapshot, page: number) => {
    if (data.results.length === size || data.state === "complete") {
      pages.current.set(page, data.results);
      if (pages.current.size > 12) pages.current.delete(pages.current.keys().next().value!);
    }
    display({data, page});
  }, [display, size]);

  const load = useCallback(async (page: number, resume = false, poll = false) => {
    const prev = active.current;
    if (!prev || !token) return false;
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    if (!poll) setPending(page);
    const cached = pages.current.get(page);
    if (!poll && !resume && cached && prev.data.state === "complete") {
      display({...prev, page, data: {...prev.data, results: cached}});
      setPending(null);
      return true;
    }
    try {
      let retries = 0;
      let data: Snapshot;
      while (true) {
        try {
          data = await searchService.linkedPage(prev.data.search_id, page, size, token, resume, controller.signal);
          break;
        } catch (error) {
          const transient = !(error instanceof ApiError) || [429, 500, 502, 503, 504].includes(error.status);
          if (resume || controller.signal.aborted || !transient || retries >= 2) throw error;
          await new Promise<void>((resolve, reject) => {
            const timer = window.setTimeout(() => {
              controller.signal.removeEventListener("abort", abort);
              resolve();
            }, 1000 * (retries + 1));
            const abort = () => {
              window.clearTimeout(timer);
              reject(new DOMException("Request canceled", "AbortError"));
            };
            controller.signal.addEventListener("abort", abort, { once: true });
            if (controller.signal.aborted) abort();
          });
          retries++;
        }
      }
      if (controller.signal.aborted) return false;
      remember(data, page);
      return true;
    } catch (e) {
      if (!controller.signal.aborted) {
        const expired = e instanceof ApiError && [404, 410].includes(e.status);
        display({...prev, interrupted: !expired, expired});
      }
      return false;
    } finally {
      if (!controller.signal.aborted) setPending(null);
    }
  }, [display, remember, size, token]);

  useEffect(() => {
    if (pending || !view || view.data.state !== "running" || view.interrupted || view.expired) return;
    const timer = window.setTimeout(() => { void load(view.page, false, true); }, 1250);
    return () => clearTimeout(timer);
  }, [load, view, pending]);

  useEffect(() => () => { request.current?.abort(); }, [token]);
  return { view, pending, clear, remember, load };
}

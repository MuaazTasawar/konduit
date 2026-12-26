"use client";

import { useEffect, useState } from "react";
import { getJSON } from "./api";

interface State<T> {
  url: string | null;
  data?: T;
  error?: string;
}

/**
 * Loads a URL and refreshes it while the tab is visible. The previous result
 * stays available during a reload, so lists do not flash empty when a filter
 * changes. Pass null to load nothing.
 */
export function usePolling<T>(url: string | null, intervalMs = 10_000) {
  const [state, setState] = useState<State<T>>({ url: null });

  useEffect(() => {
    if (!url) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let running = false;

    async function load() {
      if (running) return;
      running = true;
      clearTimeout(timer);
      try {
        const data = await getJSON<T>(url!, abort.signal);
        if (!abort.signal.aborted) setState({ url, data });
      } catch (e) {
        if (abort.signal.aborted) return;
        const error = e instanceof Error ? e.message : "Request failed";
        setState((prev) => ({ url, data: prev.data, error }));
      }
      running = false;
      if (!abort.signal.aborted && !document.hidden) timer = setTimeout(load, intervalMs);
    }
    const onVisible = () => {
      if (!document.hidden) load();
    };

    load();
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      abort.abort();
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", onVisible);
    };
  }, [url, intervalMs]);

  return { data: state.data, error: state.error, loading: url !== null && state.url !== url };
}

"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useCallback } from "react";

/** Keeps filters in the URL, so a view can be bookmarked and shared. */
export function useFilters() {
  const router = useRouter();
  const pathname = usePathname();
  const search = useSearchParams();

  const get = (key: string, fallback = "") => search.get(key) ?? fallback;
  const set = useCallback(
    (changes: Record<string, string>) => {
      const next = new URLSearchParams(search);
      for (const [key, value] of Object.entries(changes)) {
        if (value) next.set(key, value);
        else next.delete(key);
      }
      const query = next.toString();
      router.replace(query ? `${pathname}?${query}` : pathname, { scroll: false });
    },
    [router, pathname, search],
  );
  return { get, set };
}

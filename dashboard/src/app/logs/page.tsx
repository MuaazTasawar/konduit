import type { Metadata } from "next";
import { Suspense } from "react";
import LogsView from "@/components/LogsView";

export const metadata: Metadata = { title: "Logs" };

export default function Page() {
  return <Suspense><LogsView /></Suspense>;
}

import type { Metadata } from "next";
import { Suspense } from "react";
import AnomaliesView from "@/components/AnomaliesView";

export const metadata: Metadata = { title: "Anomalies" };

export default function Page() {
  return <Suspense><AnomaliesView /></Suspense>;
}

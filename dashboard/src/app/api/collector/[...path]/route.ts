import type { NextRequest } from "next/server";

export const dynamic = "force-dynamic";

const RESOURCES = new Set(["overview", "traces", "logs", "metrics", "anomalies"]);

/**
 * Forwards read-only queries to the collector. The browser never learns the
 * collector's address or its API key.
 */
export async function GET(request: NextRequest, { params }: { params: Promise<{ path: string[] }> }) {
  const { path } = await params;
  if (!RESOURCES.has(path[0]) || path.length > 2 || path.includes("..") || path.includes(".")) {
    return Response.json({ error: "not found" }, { status: 404 });
  }

  const base = process.env.COLLECTOR_URL || "http://localhost:4317";
  const url = new URL(`/api/v1/${path.map(encodeURIComponent).join("/")}`, base);
  url.search = request.nextUrl.search;

  const headers: HeadersInit = {};
  if (process.env.READ_API_KEY) headers.Authorization = `Bearer ${process.env.READ_API_KEY}`;

  let upstream: Response;
  try {
    upstream = await fetch(url, { headers, cache: "no-store", signal: AbortSignal.timeout(15_000) });
  } catch (error) {
    console.error("collector request failed:", error);
    return Response.json({ error: "The collector is not reachable." }, { status: 502 });
  }
  if (upstream.status === 401) {
    // Passing 401 on would make the browser ask the user for a password.
    console.error("collector rejected READ_API_KEY");
    return Response.json({ error: "The dashboard's READ_API_KEY was rejected by the collector." }, { status: 502 });
  }
  return new Response(upstream.body, {
    status: upstream.status,
    headers: { "Content-Type": "application/json", "Cache-Control": "no-store" },
  });
}

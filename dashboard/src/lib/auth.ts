export type AuthDecision = "allow" | "challenge" | "misconfigured";

interface AuthEnv {
  NODE_ENV?: string;
  DASHBOARD_USER?: string;
  DASHBOARD_PASSWORD?: string;
  DASHBOARD_ALLOW_ANONYMOUS?: string;
}

async function digest(text: string): Promise<Uint8Array> {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text)));
}

/** Compares hashes, so the time taken says nothing about the secret. */
async function sameSecret(a: string, b: string): Promise<boolean> {
  const [x, y] = await Promise.all([digest(a), digest(b)]);
  let diff = 0;
  for (let i = 0; i < x.length; i++) diff |= x[i] ^ y[i];
  return diff === 0;
}

function decodeBasic(header: string | null): string | null {
  const encoded = header?.match(/^Basic\s+(\S+)$/i)?.[1];
  if (!encoded) return null;
  try {
    return new TextDecoder().decode(Uint8Array.from(atob(encoded), (c) => c.charCodeAt(0)));
  } catch {
    return null;
  }
}

/**
 * Decides whether a request may see the dashboard. A production build without
 * a password refuses to serve, so telemetry is never exposed by accident.
 */
export async function authorize(header: string | null, env: AuthEnv): Promise<AuthDecision> {
  const password = env.DASHBOARD_PASSWORD;
  if (!password) {
    const open = env.NODE_ENV !== "production" || env.DASHBOARD_ALLOW_ANONYMOUS === "true";
    return open ? "allow" : "misconfigured";
  }
  const given = decodeBasic(header);
  if (given === null) return "challenge";
  const expected = `${env.DASHBOARD_USER || "admin"}:${password}`;
  return (await sameSecret(given, expected)) ? "allow" : "challenge";
}

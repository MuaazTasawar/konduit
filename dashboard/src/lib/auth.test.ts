import { describe, expect, it } from "vitest";
import { authorize } from "./auth";

const basic = (s: string) => `Basic ${Buffer.from(s).toString("base64")}`;
const env = { NODE_ENV: "production", DASHBOARD_PASSWORD: "pässword" };

describe("authorize", () => {
  it("refuses to serve production without a password", async () => {
    expect(await authorize(null, { NODE_ENV: "production" })).toBe("misconfigured");
    expect(await authorize(null, { NODE_ENV: "production", DASHBOARD_ALLOW_ANONYMOUS: "true" })).toBe("allow");
    expect(await authorize(null, { NODE_ENV: "development" })).toBe("allow");
  });

  it("checks both user and password", async () => {
    expect(await authorize(basic("admin:pässword"), env)).toBe("allow");
    expect(await authorize(basic("root:pässword"), env)).toBe("challenge");
    expect(await authorize(basic("root:pässword"), { ...env, DASHBOARD_USER: "root" })).toBe("allow");
    for (const bad of [null, "", "Bearer x", "Basic !!!", basic("admin:wrong"), basic("admin")]) {
      expect(await authorize(bad, env)).toBe("challenge");
    }
  });
});

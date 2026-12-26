import { NextResponse, type NextRequest } from "next/server";
import { authorize } from "@/lib/auth";

/** Runs before every page and API route except the ones excluded below. */
export async function proxy(request: NextRequest) {
  switch (await authorize(request.headers.get("authorization"), process.env)) {
    case "allow":
      return NextResponse.next();
    case "challenge":
      return new NextResponse("Authentication required", {
        status: 401,
        headers: { "WWW-Authenticate": 'Basic realm="Konduit", charset="UTF-8"' },
      });
    case "misconfigured":
      return new NextResponse(
        "Set DASHBOARD_PASSWORD, or DASHBOARD_ALLOW_ANONYMOUS=true to serve the dashboard without a login.",
        { status: 503 },
      );
  }
}

export const config = {
  matcher: ["/((?!_next/static|api/health$|icon.svg$).*)"],
};

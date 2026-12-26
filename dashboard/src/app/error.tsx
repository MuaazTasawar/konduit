"use client";

export default function ErrorPage({ reset }: { error: Error; reset: () => void }) {
  return (
    <div className="card empty stack-sm" role="alert">
      <h1>This page stopped working</h1>
      <p>Your telemetry is not affected.</p>
      <div><button className="button" onClick={reset}>Try again</button></div>
    </div>
  );
}

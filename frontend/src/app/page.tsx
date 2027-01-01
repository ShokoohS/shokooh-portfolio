import { Suspense } from "react";
import { ApiStatusCard, ApiStatusSkeleton } from "@/components/api-status-card";

export default function Home() {
  return (
    <main className="mx-auto flex w-full max-w-3xl flex-1 flex-col justify-center gap-10 px-6 py-24">
      <header className="flex flex-col gap-3">
        <p className="text-muted font-mono text-sm tracking-wide">Milestone M1 — foundation</p>
        <h1 className="text-3xl font-semibold tracking-tight sm:text-4xl">
          Shokooh Saboori — engineering portfolio platform
        </h1>
        <p className="text-muted max-w-prose">
          The runnable foundation is in place: configuration, database migrations, caching that
          degrades, structured logging and health probes. Public pages and the content management
          system arrive in later milestones.
        </p>
      </header>

      <section
        aria-labelledby="api-status-heading"
        className="border-border bg-surface rounded-lg border p-6"
      >
        <h2 id="api-status-heading" className="text-muted text-sm font-medium tracking-wide">
          Backend readiness
        </h2>

        <Suspense fallback={<ApiStatusSkeleton />}>
          <ApiStatusCard />
        </Suspense>
      </section>
    </main>
  );
}

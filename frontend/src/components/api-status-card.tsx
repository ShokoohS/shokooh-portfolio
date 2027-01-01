import { getApiStatus } from "@/lib/api-status";

const statusStyles: Record<string, string> = {
  ok: "text-success",
  degraded: "text-warning",
  unavailable: "text-danger",
  unreachable: "text-danger",
};

export function ApiStatusSkeleton() {
  return (
    <div aria-hidden className="animate-pulse">
      <div className="bg-surface-raised h-8 w-32 rounded" />
      <div className="mt-5 grid gap-2">
        <div className="bg-surface-raised h-4 w-full rounded" />
        <div className="bg-surface-raised h-4 w-full rounded" />
      </div>
    </div>
  );
}

export async function ApiStatusCard() {
  const status = await getApiStatus();

  return (
    <>
      <p className={`mt-2 font-mono text-2xl ${statusStyles[status.status] ?? "text-muted"}`}>
        {status.status}
      </p>

      {status.components ? (
        <dl className="mt-5 grid gap-2 text-sm">
          {Object.entries(status.components).map(([name, component]) => (
            <div key={name} className="flex items-baseline justify-between gap-4">
              <dt className="text-muted font-mono">{name}</dt>
              <dd className={statusStyles[component.status] ?? "text-muted"}>{component.status}</dd>
            </div>
          ))}
        </dl>
      ) : (
        <p className="text-muted mt-4 text-sm">{status.detail}</p>
      )}
    </>
  );
}

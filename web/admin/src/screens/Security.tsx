import { useState } from "react";
import { api } from "../api/client";
import { Card, DataRow, EmptyState, ErrorState, Loading, PageHeader, Segmented } from "../components/UI";
import { useResource } from "../hooks";

type View = "events" | "audit";

export function Security() {
  const [view, setView] = useState<View>("events");
  const events = useResource(() => api.get<{ items: Record<string, unknown>[] }>("/security-events"), [view === "events" ? 1 : 0]);
  const audit = useResource(() => api.get<{ items: Record<string, unknown>[] }>("/audit"), [view === "audit" ? 1 : 0]);
  const active = view === "events" ? events : audit;

  return (
    <>
      <PageHeader title="Security" subtitle="Signals and immutable audit trail" />
      <Segmented value={view} onChange={setView} options={[{ value: "events", label: "Events" }, { value: "audit", label: "Audit" }]} />
      {active.loading && <Loading />}
      {active.error && <ErrorState error={active.error} onRetry={active.reload} />}
      {!active.loading && active.data?.items.length === 0 && <EmptyState title="Nothing here" />}
      <div className="stack">
        {active.data?.items.map((item, index) => (
          <Card key={index}>
            <DataRow title={String(item.kind ?? item.action ?? "event")} detail={formatDate(item.at ?? item.created_at)} />
            {Boolean(item.actor_id || item.business_id) && <DataRow title="Actor" detail={String(item.actor_id ?? item.business_id)} />}
            {Boolean(item.entity) && <DataRow title="Entity" detail={`${String(item.entity)} · ${String(item.entity_id ?? "")}`} />}
            {Boolean(item.detail) && <pre className="json">{JSON.stringify(item.detail, null, 2)}</pre>}
          </Card>
        ))}
      </div>
    </>
  );
}

function formatDate(value: unknown): string {
  return value ? new Date(String(value)).toLocaleString() : "—";
}

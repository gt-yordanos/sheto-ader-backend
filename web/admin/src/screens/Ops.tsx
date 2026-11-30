import { useState } from "react";
import { api, ApiError } from "../api/client";
import * as authApi from "../api/auth";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader, Segmented } from "../components/UI";
import { useResource } from "../hooks";

type View = "settings" | "admins" | "sessions";

export function Ops() {
  const [view, setView] = useState<View>("settings");
  const [selected, setSelected] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const { logout } = useAuth();
  const settings = useResource(() => api.get<{ items: Record<string, unknown>[] }>("/ops/settings"), [view === "settings" ? 1 : 0]);
  const admins = useResource(() => api.get<{ items: Record<string, unknown>[] }>("/ops/admins"), [view === "admins" ? 1 : 0]);
  const sessions = useResource(() => authApi.sessions(), [view === "sessions" ? 1 : 0]);
  const active = view === "settings" ? settings : view === "admins" ? admins : sessions;

  async function saveSetting() {
    if (!selected) return;
    setBusy(true);
    setError(null);
    try {
      let value: unknown = draft;
      try { value = JSON.parse(draft); } catch { value = draft; }
      await api.put(`/ops/settings/${selected}`, { value });
      setSelected(null);
      settings.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  async function revoke(id: string) {
    setBusy(true);
    try {
      await authApi.revokeSession(id);
      sessions.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Operations" subtitle="Settings, admins and sessions" action={<Button variant="ghost" onClick={logout}>Sign out</Button>} />
      <Segmented value={view} onChange={setView} options={[
        { value: "settings", label: "Settings" }, { value: "admins", label: "Admins" }, { value: "sessions", label: "Sessions" },
      ]} />
      {active.loading && <Loading />}
      {active.error && <ErrorState error={active.error} onRetry={active.reload} />}
      {!active.loading && active.data?.items.length === 0 && <EmptyState title="Nothing to show" />}
      <div className="stack">
        {view === "settings" && settings.data?.items.map((item, index) => (
          <Card key={index}>
            <DataRow title={String(item.key)} detail={JSON.stringify(item.value)} />
            <Button variant="ghost" onClick={() => { setSelected(String(item.key)); setDraft(JSON.stringify(item.value)); }}>Edit</Button>
          </Card>
        ))}
        {view === "admins" && admins.data?.items.map((item, index) => (
          <Card key={index}>
            <DataRow title={String(item.name)} detail={String(item.phone)} trailing={<Chip tone={item.status === "active" ? "good" : "bad"}>{String(item.role)}</Chip>} />
          </Card>
        ))}
        {view === "sessions" && sessions.data?.items.map((item, index) => (
          <Card key={index}>
            <DataRow title={`Session ${index + 1}`} detail={`Created ${formatDate(item.created_at)} · expires ${formatDate(item.expires_at)}`} trailing={<Chip tone={item.revoked_at ? "bad" : "good"}>{item.revoked_at ? "revoked" : "active"}</Chip>} />
            {!item.revoked_at && <Button variant="ghost" disabled={busy} onClick={() => revoke(item.id)}>Revoke</Button>}
          </Card>
        ))}
      </div>
      <BottomSheet open={Boolean(selected)} title="Edit setting" onClose={() => setSelected(null)}>
        <div className="stack">
          <Field label="JSON or text value"><textarea value={draft} onChange={(event) => setDraft(event.target.value)} rows={6} /></Field>
          {error && <ErrorState error={error} />}
          <Button disabled={busy} onClick={saveSetting}>{busy ? "Saving…" : "Save"}</Button>
        </div>
      </BottomSheet>
    </>
  );
}

function formatDate(value: string | null): string {
  return value ? new Date(value).toLocaleString() : "—";
}

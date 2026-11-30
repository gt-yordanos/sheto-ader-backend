import { useState } from "react";
import { api, ApiError } from "../api/client";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Loading, PageHeader } from "../components/UI";
import { useResource } from "../hooks";

interface Business {
  id: string;
  name: string;
  type: string;
  status: string;
  owner_phone?: string;
  plan_code?: string;
  ends_at?: string;
  created_at: string;
}

interface Detail {
  business: Business & { owner_name?: string };
  subscription_history: Record<string, unknown>[];
  payments: Record<string, unknown>[];
  usage: { team_members: number; sales: number };
  rejected_scans: number;
}

export function Businesses() {
  const [search, setSearch] = useState("");
  const [selected, setSelected] = useState<string | null>(null);
  const [detail, setDetail] = useState<Detail | null>(null);
  const [busy, setBusy] = useState(false);
  const [actionError, setActionError] = useState<ApiError | null>(null);
  const { requireStepUp } = useAuth();
  const list = useResource(() => api.get<{ items: Business[] }>(`/businesses?search=${encodeURIComponent(search)}`), [search]);

  async function openDetail(id: string) {
    setSelected(id);
    setDetail(null);
    setActionError(null);
    try {
      setDetail(await api.get<Detail>(`/businesses/${id}`));
    } catch (caught) {
      setActionError(caught as ApiError);
    }
  }

  async function changeStatus(id: string, suspend: boolean) {
    setBusy(true);
    setActionError(null);
    try {
      const token = suspend ? await requireStepUp() : undefined;
      if (suspend) await api.post(`/businesses/${id}/suspend`, undefined, token);
      else await api.post(`/businesses/${id}/activate`);
      await openDetail(id);
      list.reload();
    } catch (caught) {
      setActionError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Businesses" subtitle="Search, inspect and manage shops" />
      <Card className="search-card">
        <input value={search} onChange={(event) => setSearch(event.target.value)} placeholder="Search name or owner phone" />
      </Card>
      {list.loading && <Loading />}
      {list.error && <ErrorState error={list.error} onRetry={list.reload} />}
      {!list.loading && list.data?.items.length === 0 && <EmptyState title="No businesses found" detail="Try another search." />}
      <div className="stack">
        {list.data?.items.map((item) => (
          <button key={item.id} className="list-card" onClick={() => openDetail(item.id)}>
            <div className="list-card-head">
              <strong>{item.name}</strong>
              <Chip tone={item.status === "active" ? "good" : "bad"}>{item.status}</Chip>
            </div>
            <span>{item.owner_phone ?? "No owner phone"}</span>
            <div className="list-card-foot">
              <Chip tone="brand">{item.plan_code || "no plan"}</Chip>
              {item.ends_at && <small>ends {new Date(item.ends_at).toLocaleDateString()}</small>}
            </div>
          </button>
        ))}
      </div>
      {actionError && !selected && <ErrorState error={actionError} />}
      <BottomSheet open={Boolean(selected)} title="Business detail" onClose={() => setSelected(null)}>
        {!detail && <Loading />}
        {actionError && selected && <ErrorState error={actionError} />}
        {detail && (
          <div className="stack">
            <Card>
              <DataRow title={detail.business.name} detail={`${detail.business.type} · ${detail.business.owner_name || "—"}`} trailing={<Chip tone={detail.business.status === "active" ? "good" : "bad"}>{detail.business.status}</Chip>} />
              <DataRow title="Plan" detail={detail.business.plan_code || "none"} />
              <DataRow title="Team / sales" detail={`${detail.usage.team_members} / ${detail.usage.sales}`} />
              <DataRow title="Rejected scans" detail={String(detail.rejected_scans)} />
            </Card>
            <div className="button-row">
              {detail.business.status === "active" ? (
                <Button variant="danger" disabled={busy} onClick={() => selected && changeStatus(selected, true)}>Suspend</Button>
              ) : (
                <Button variant="secondary" disabled={busy} onClick={() => selected && changeStatus(selected, false)}>Activate</Button>
              )}
            </div>
            <h3>Subscription history</h3>
            {detail.subscription_history.length === 0 && <EmptyState title="No subscriptions" />}
            {detail.subscription_history.map((row, index) => (
              <Card key={index}><DataRow title={String(row.plan_code ?? "")} detail={`${String(row.source ?? "")} · ends ${formatDate(row.ends_at)}`} /></Card>
            ))}
            <h3>Payments</h3>
            {detail.payments.length === 0 && <EmptyState title="No payments" />}
            {detail.payments.map((row, index) => (
              <Card key={index}><DataRow title={String(row.status ?? "")} detail={`${formatSantim(row.amount_santim)} · ${formatDate(row.created_at)}`} /></Card>
            ))}
          </div>
        )}
      </BottomSheet>
    </>
  );
}

function formatDate(value: unknown): string {
  if (!value) return "—";
  return new Date(String(value)).toLocaleDateString();
}

function formatSantim(value: unknown): string {
  const amount = Number(value ?? 0) / 100;
  return `${amount.toLocaleString()} ETB`;
}

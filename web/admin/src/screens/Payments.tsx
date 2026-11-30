import { useState } from "react";
import { api, ApiError } from "../api/client";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader } from "../components/UI";
import { useResource } from "../hooks";

interface Payment {
  id: string;
  status: string;
  business_name: string;
  plan_code: string;
  months: number;
  amount_santim: string;
  screenshot_key: string;
  verification_id: string | null;
  created_at: string;
}

export function Payments() {
  const [selected, setSelected] = useState<Payment | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const list = useResource(() => api.get<{ items: Payment[] }>("/payments"));

  async function review(status: "approved" | "rejected") {
    if (!selected) return;
    setBusy(true);
    setError(null);
    try {
      await api.post(`/payments/${selected.id}/${status}`, { note });
      setSelected(null);
      setNote("");
      list.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Payment review" subtitle="Approve or reject subscription evidence" />
      {list.loading && <Loading />}
      {list.error && <ErrorState error={list.error} onRetry={list.reload} />}
      {!list.loading && list.data?.items.length === 0 && <EmptyState title="Queue is clear" detail="No payments need review." />}
      <div className="stack">
        {list.data?.items.map((item) => (
          <button key={item.id} className="list-card" onClick={() => setSelected(item)}>
            <div className="list-card-head">
              <strong>{item.business_name}</strong>
              <Chip tone="warn">pending</Chip>
            </div>
            <span>{item.plan_code} · {item.months} months</span>
            <div className="list-card-foot">
              <Chip tone="brand">{(Number(item.amount_santim) / 100).toLocaleString()} ETB</Chip>
              <small>{new Date(item.created_at).toLocaleString()}</small>
            </div>
          </button>
        ))}
      </div>
      <BottomSheet open={Boolean(selected)} title="Review payment" onClose={() => setSelected(null)}>
        {selected && (
          <div className="stack">
            <Card>
              <DataRow title={selected.business_name} detail={`${selected.plan_code} · ${selected.months} months`} />
              <DataRow title="Amount" detail={`${(Number(selected.amount_santim) / 100).toLocaleString()} ETB`} />
              <DataRow title="Screenshot" detail={selected.screenshot_key || "not provided"} />
              <DataRow title="Verification" detail={selected.verification_id || "not linked"} />
            </Card>
            <Field label="Review note"><textarea value={note} onChange={(event) => setNote(event.target.value)} rows={3} /></Field>
            {error && <ErrorState error={error} />}
            <div className="button-row">
              <Button variant="danger" disabled={busy} onClick={() => review("rejected")}>Reject</Button>
              <Button disabled={busy} onClick={() => review("approved")}>Approve</Button>
            </div>
          </div>
        )}
      </BottomSheet>
    </>
  );
}

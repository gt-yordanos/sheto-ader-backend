import { useState } from "react";
import { api, ApiError } from "../api/client";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader, Segmented } from "../components/UI";
import { useResource } from "../hooks";

type StateFilter = "all" | "active" | "expiring" | "expired";

interface Subscription {
  id: string;
  business_name: string;
  plan_code: string;
  months: number;
  starts_at: string;
  ends_at: string;
  source: string;
  price_paid_santim: string;
}

export function Subscriptions() {
  const [state, setState] = useState<StateFilter>("all");
  const [grantOpen, setGrantOpen] = useState(false);
  const [businessID, setBusinessID] = useState("");
  const [planCode, setPlanCode] = useState("");
  const [months, setMonths] = useState(1);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const { requireStepUp } = useAuth();
  const list = useResource(() => api.get<{ items: Subscription[] }>(`/subscriptions?state=${state}`), [state]);

  async function grant() {
    setBusy(true);
    setError(null);
    try {
      const token = await requireStepUp();
      await api.post("/subscriptions/grant", { business_id: businessID, plan_code: planCode, months, reason }, token);
      setGrantOpen(false);
      setBusinessID("");
      setPlanCode("");
      setReason("");
      list.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Subscriptions" subtitle="Filters and manual grants" action={<Button onClick={() => setGrantOpen(true)}>Grant</Button>} />
      <Segmented value={state} onChange={setState} options={[
        { value: "all", label: "All" }, { value: "active", label: "Active" },
        { value: "expiring", label: "Expiring" }, { value: "expired", label: "Expired" },
      ]} />
      {list.loading && <Loading />}
      {list.error && <ErrorState error={list.error} onRetry={list.reload} />}
      {!list.loading && list.data?.items.length === 0 && <EmptyState title="No subscriptions" />}
      <div className="stack">
        {list.data?.items.map((item) => (
          <Card key={item.id}>
            <DataRow title={item.business_name} detail={`${item.plan_code} · ${item.months} months`} trailing={<Chip tone="brand">{item.source}</Chip>} />
            <DataRow title="Expires" detail={new Date(item.ends_at).toLocaleDateString()} />
          </Card>
        ))}
      </div>
      <BottomSheet open={grantOpen} title="Manual grant" onClose={() => setGrantOpen(false)}>
        <div className="stack">
          <Field label="Business ID"><input value={businessID} onChange={(event) => setBusinessID(event.target.value)} /></Field>
          <Field label="Plan code"><input value={planCode} onChange={(event) => setPlanCode(event.target.value)} placeholder="starter" /></Field>
          <Field label="Months">
            <select value={months} onChange={(event) => setMonths(Number(event.target.value))}>
              {[1, 3, 6, 12].map((value) => <option key={value} value={value}>{value}</option>)}
            </select>
          </Field>
          <Field label="Reason"><textarea value={reason} onChange={(event) => setReason(event.target.value)} rows={3} /></Field>
          {error && <ErrorState error={error} />}
          <Button disabled={busy || !businessID || !planCode || !reason} onClick={grant}>{busy ? "Granting…" : "Grant with step-up"}</Button>
        </div>
      </BottomSheet>
    </>
  );
}

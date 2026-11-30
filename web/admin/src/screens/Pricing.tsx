import { useState } from "react";
import { api, ApiError } from "../api/client";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader, Segmented } from "../components/UI";
import { useResource } from "../hooks";

type PriceView = "current" | "history";

interface Plan { code: string; name: string; max_users: number | null; active: boolean }
interface Price {
  id: string; plan_code: string; months: number; amount_santim: string;
  effective_from: string; reason?: string; created_at: string;
}

export function Pricing() {
  const [view, setView] = useState<PriceView>("current");
  const [open, setOpen] = useState(false);
  const [planCode, setPlanCode] = useState("");
  const [months, setMonths] = useState(1);
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const { requireStepUp } = useAuth();
  const plans = useResource(() => api.get<{ items: Plan[] }>("/plans"));
  const prices = useResource(() => api.get<{ items: Price[] }>(view === "current" ? "/prices" : "/prices/history"), [view]);

  async function createPrice() {
    setBusy(true);
    setError(null);
    try {
      const token = await requireStepUp();
      await api.post("/prices", {
        plan_code: planCode,
        months,
        amount_santim: Math.round(Number(amount) * 100),
        effective_from: new Date().toISOString(),
        reason,
      }, token);
      setOpen(false);
      setAmount("");
      setReason("");
      prices.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Pricing" subtitle="Plan prices and effective history" action={<Button onClick={() => setOpen(true)}>New price</Button>} />
      <Segmented value={view} onChange={setView} options={[{ value: "current", label: "Current" }, { value: "history", label: "History" }]} />
      {plans.loading && <Loading />}
      {!plans.loading && plans.data && (
        <Card>
          <strong>Plans</strong>
          {plans.data.items.map((plan) => (
            <DataRow key={plan.code} title={plan.name} detail={`${plan.code} · ${plan.max_users ?? "∞"} users`} trailing={<Chip tone={plan.active ? "good" : "bad"}>{plan.active ? "active" : "off"}</Chip>} />
          ))}
        </Card>
      )}
      {prices.loading && <Loading />}
      {prices.error && <ErrorState error={prices.error} onRetry={prices.reload} />}
      {!prices.loading && prices.data?.items.length === 0 && <EmptyState title="No prices yet" />}
      <div className="stack">
        {prices.data?.items.map((price) => (
          <Card key={price.id}>
            <DataRow title={`${price.plan_code} · ${price.months} months`} detail={`${(Number(price.amount_santim) / 100).toLocaleString()} ETB`} trailing={<Chip tone="brand">{(Number(price.amount_santim) / 100).toLocaleString()}</Chip>} />
            <DataRow title="Effective" detail={new Date(price.effective_from).toLocaleString()} />
            {price.reason && <DataRow title="Reason" detail={price.reason} />}
          </Card>
        ))}
      </div>
      <BottomSheet open={open} title="New price" onClose={() => setOpen(false)}>
        <div className="stack">
          <Field label="Plan">
            <select value={planCode} onChange={(event) => setPlanCode(event.target.value)}>
              <option value="">Select plan</option>
              {plans.data?.items.map((plan) => <option key={plan.code} value={plan.code}>{plan.name}</option>)}
            </select>
          </Field>
          <Field label="Months">
            <select value={months} onChange={(event) => setMonths(Number(event.target.value))}>
              {[1, 3, 6, 12].map((value) => <option key={value} value={value}>{value}</option>)}
            </select>
          </Field>
          <Field label="Amount (ETB)"><input value={amount} onChange={(event) => setAmount(event.target.value)} inputMode="decimal" /></Field>
          <Field label="Reason"><textarea value={reason} onChange={(event) => setReason(event.target.value)} rows={3} /></Field>
          {error && <ErrorState error={error} />}
          <Button disabled={busy || !planCode || !amount || !reason} onClick={createPrice}>{busy ? "Saving…" : "Save with step-up"}</Button>
        </div>
      </BottomSheet>
    </>
  );
}

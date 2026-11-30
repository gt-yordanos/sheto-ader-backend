import { useState } from "react";
import { api, ApiError } from "../api/client";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader } from "../components/UI";
import { useResource } from "../hooks";

interface Account {
  id: string;
  kind: string;
  provider_code: string;
  label: string;
  holder_name: string;
  acct_last4: string;
  phone: string | null;
  active: boolean;
}

export function Accounts() {
  const [open, setOpen] = useState(false);
  const [kind, setKind] = useState("bank");
  const [providerCode, setProviderCode] = useState("");
  const [label, setLabel] = useState("");
  const [holderName, setHolderName] = useState("");
  const [acctNumber, setAcctNumber] = useState("");
  const [phone, setPhone] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const list = useResource(() => api.get<{ items: Account[] }>("/platform-accounts"));

  async function save() {
    setBusy(true);
    setError(null);
    try {
      await api.post("/platform-accounts", { kind, provider_code: providerCode, label, holder_name: holderName, acct_number: acctNumber, phone });
      setOpen(false);
      setLabel("");
      setHolderName("");
      setAcctNumber("");
      setPhone("");
      list.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Platform accounts" subtitle="Receiving accounts used for subscriptions" action={<Button onClick={() => setOpen(true)}>Add</Button>} />
      {list.loading && <Loading />}
      {list.error && <ErrorState error={list.error} onRetry={list.reload} />}
      {!list.loading && list.data?.items.length === 0 && <EmptyState title="No accounts" />}
      <div className="stack">
        {list.data?.items.map((item) => (
          <Card key={item.id}>
            <DataRow title={item.label} detail={`${item.kind} · ${item.provider_code}`} trailing={<Chip tone={item.active ? "good" : "bad"}>{item.active ? "active" : "off"}</Chip>} />
            <DataRow title="Holder" detail={item.holder_name} />
            <DataRow title="Account" detail={item.acct_last4 ? `••••${item.acct_last4}` : "—"} />
          </Card>
        ))}
      </div>
      <BottomSheet open={open} title="New platform account" onClose={() => setOpen(false)}>
        <div className="stack">
          <Field label="Kind">
            <select value={kind} onChange={(event) => setKind(event.target.value)}>
              <option value="bank">Bank</option><option value="wallet">Wallet</option>
            </select>
          </Field>
          <Field label="Provider code"><input value={providerCode} onChange={(event) => setProviderCode(event.target.value)} placeholder="cbe" /></Field>
          <Field label="Label"><input value={label} onChange={(event) => setLabel(event.target.value)} /></Field>
          <Field label="Holder name"><input value={holderName} onChange={(event) => setHolderName(event.target.value)} /></Field>
          <Field label="Account number"><input value={acctNumber} onChange={(event) => setAcctNumber(event.target.value)} /></Field>
          <Field label="Phone"><input value={phone} onChange={(event) => setPhone(event.target.value)} /></Field>
          {error && <ErrorState error={error} />}
          <Button disabled={busy || !providerCode || !label || !holderName} onClick={save}>{busy ? "Saving…" : "Save account"}</Button>
        </div>
      </BottomSheet>
    </>
  );
}

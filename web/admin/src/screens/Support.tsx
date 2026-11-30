import { useState } from "react";
import { api, ApiError } from "../api/client";
import { Button, Card, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader } from "../components/UI";

interface Claim {
  provider: string;
  ref_canonical: string;
  purpose: string;
  claimed_at: string;
  business_name: string;
}

export function Support() {
  const [provider, setProvider] = useState("");
  const [ref, setRef] = useState("");
  const [items, setItems] = useState<Claim[]>([]);
  const [loading, setLoading] = useState(false);
  const [searched, setSearched] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  async function search() {
    setLoading(true);
    setSearched(true);
    setError(null);
    try {
      const query = new URLSearchParams({ provider, ref });
      const result = await api.get<{ items: Claim[] }>(`/support/receipts?${query}`);
      setItems(result.items);
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setLoading(false);
    }
  }

  return (
    <>
      <PageHeader title="Support lookup" subtitle="Find who used a receipt first" />
      <Card className="stack">
        <Field label="Provider"><input value={provider} onChange={(event) => setProvider(event.target.value)} placeholder="cbe" /></Field>
        <Field label="Receipt reference"><input value={ref} onChange={(event) => setRef(event.target.value)} /></Field>
        <Button disabled={!ref || loading} onClick={search}>{loading ? "Searching…" : "Search"}</Button>
      </Card>
      {error && <ErrorState error={error} />}
      {loading && <Loading />}
      {searched && !loading && items.length === 0 && <EmptyState title="No claim found" detail="This receipt has not been used yet." />}
      <div className="stack">
        {items.map((item, index) => (
          <Card key={index}>
            <DataRow title={item.business_name} detail={`${item.provider} · ${item.purpose}`} />
            <DataRow title="Claimed at" detail={new Date(item.claimed_at).toLocaleString()} />
            <DataRow title="Reference" detail={item.ref_canonical} />
          </Card>
        ))}
      </div>
    </>
  );
}

import { useState } from "react";
import { api, ApiError } from "../api/client";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "../components/BottomSheet";
import { Button, Card, Chip, DataRow, EmptyState, ErrorState, Field, Loading, PageHeader } from "../components/UI";
import { useResource } from "../hooks";

interface Provider {
  code: string;
  name: string;
  kind: string;
  status: string;
  geo_restricted: boolean;
  enabled_variants: string;
  variant_count: string;
  priority: number;
}

interface Variant {
  variant_code: string;
  generation: string;
  enabled: boolean;
  active_version: string;
  fixture_count: string;
  latest_state: string;
  input_modes: string[];
}

interface VariantDetail {
  variant_code: string;
  provider_status: string;
  enabled: boolean;
  active_version: number;
  checked_at: string | null;
  shape_ok: boolean | null;
  latency_ms: number | null;
  fixture_count: string;
  not_found_count: string;
}

export function Providers() {
  const [code, setCode] = useState<string | null>(null);
  const [variant, setVariant] = useState<string | null>(null);
  const [detail, setDetail] = useState<VariantDetail | null>(null);
  const [fixtures, setFixtures] = useState<Record<string, unknown>[]>([]);
  const [secretName, setSecretName] = useState("");
  const [secretValue, setSecretValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);
  const { requireStepUp } = useAuth();
  const providers = useResource(() => api.get<{ items: Provider[] }>("/providers"));
  const variants = useResource(() => code ? api.get<{ items: Variant[] }>(`/providers/code/${code}/variants`) : Promise.resolve({ items: [] }), [code]);

  async function openVariant(value: string) {
    setVariant(value);
    setDetail(null);
    setFixtures([]);
    setError(null);
    try {
      const [details, fixtureData] = await Promise.all([
        api.get<VariantDetail>(`/providers/variants/${value}`),
        api.get<{ items: Record<string, unknown>[] }>(`/providers/variants/${value}/fixtures`),
      ]);
      setDetail(details);
      setFixtures(fixtureData.items);
    } catch (caught) {
      setError(caught as ApiError);
    }
  }

  async function action(path: string, stepUp = false) {
    if (!variant) return;
    setBusy(true);
    setError(null);
    try {
      const token = stepUp ? await requireStepUp() : undefined;
      await api.post(`/providers/variants/${variant}/${path}`, undefined, token);
      await openVariant(variant);
      variants.reload();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  async function testConsole() {
    if (!variant) return;
    setBusy(true);
    setError(null);
    try {
      const result = await api.post<{ items: Record<string, unknown>[] }>(`/providers/variants/${variant}/test`);
      setFixtures(result.items);
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  async function saveSecret() {
    if (!code || !secretName || !secretValue) return;
    setBusy(true);
    setError(null);
    try {
      await api.put(`/secrets/${code}/${secretName}`, { value: secretValue });
      setSecretName("");
      setSecretValue("");
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <PageHeader title="Providers" subtitle="Variants, health and publish controls" />
      {providers.loading && <Loading />}
      {providers.error && <ErrorState error={providers.error} onRetry={providers.reload} />}
      <div className="provider-grid">
        {providers.data?.items.map((provider) => (
          <button key={provider.code} className={`provider-card ${code === provider.code ? "selected" : ""}`} onClick={() => setCode(provider.code)}>
            <div className="provider-top">
              <span className="provider-mark">{provider.code.slice(0, 2).toUpperCase()}</span>
              <Chip tone={provider.status === "live" ? "good" : "warn"}>{provider.status}</Chip>
            </div>
            <strong>{provider.name}</strong>
            <small>{provider.enabled_variants}/{provider.variant_count} variants enabled</small>
          </button>
        ))}
      </div>
      {code && (
        <Card>
          <div className="section-head">
            <strong>Variants · {code}</strong>
            <Button variant="ghost" onClick={() => setCode(null)}>Close</Button>
          </div>
          {variants.loading && <Loading />}
          {!variants.loading && variants.data?.items.length === 0 && <EmptyState title="No variants" />}
          {variants.data?.items.map((item) => (
            <button key={item.variant_code} className="variant-row" onClick={() => openVariant(item.variant_code)}>
              <div>
                <strong>{item.variant_code}</strong>
                <span>{item.generation} · v{item.active_version} · {item.fixture_count} fixtures</span>
              </div>
              <Chip tone={item.enabled ? "good" : "bad"}>{item.enabled ? "enabled" : "disabled"}</Chip>
            </button>
          ))}
          <div className="stack">
            <h3>Write-only secret</h3>
            <Field label="Secret name"><input value={secretName} onChange={(event) => setSecretName(event.target.value)} /></Field>
            <Field label="Value"><input type="password" value={secretValue} onChange={(event) => setSecretValue(event.target.value)} /></Field>
            <Button variant="secondary" disabled={busy || !secretName || !secretValue} onClick={saveSecret}>Save secret</Button>
          </div>
        </Card>
      )}
      <BottomSheet open={Boolean(variant)} title={variant ?? "Variant"} onClose={() => setVariant(null)}>
        {!detail && <Loading />}
        {error && <ErrorState error={error} />}
        {detail && (
          <div className="stack">
            <Card>
              <DataRow title="State" detail={detail.provider_status} trailing={<Chip tone={detail.enabled ? "good" : "bad"}>{detail.enabled ? "enabled" : "disabled"}</Chip>} />
              <DataRow title="Active version" detail={`v${detail.active_version}`} />
              <DataRow title="Fixture count" detail={String(detail.fixture_count)} />
              <DataRow title="Not found events" detail={String(detail.not_found_count)} />
              <DataRow title="Last probe" detail={detail.checked_at ? `${new Date(detail.checked_at).toLocaleString()} · ${detail.latency_ms ?? "—"}ms` : "never"} />
            </Card>
            <div className="button-row wrap">
              <Button variant="ghost" disabled={busy} onClick={testConsole}>Test console</Button>
              <Button variant="secondary" disabled={busy} onClick={() => action("rollback")}>Rollback</Button>
              <Button variant="danger" disabled={busy} onClick={() => action("kill-switch")}>Kill switch</Button>
              <Button disabled={busy} onClick={() => action("publish", true)}>Publish</Button>
            </div>
            <h3>Fixtures</h3>
            {fixtures.length === 0 && <EmptyState title="No fixtures" detail="Publish requires at least one fixture." />}
            {fixtures.map((fixture, index) => (
              <Card key={index}><DataRow title={String(fixture.label ?? `Fixture ${index + 1}`)} detail={JSON.stringify(fixture.expected ?? {})} /></Card>
            ))}
          </div>
        )}
      </BottomSheet>
    </>
  );
}

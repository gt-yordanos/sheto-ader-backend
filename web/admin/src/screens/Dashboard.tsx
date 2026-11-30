import { api } from "../api/client";
import { Card, Chip, ErrorState, Loading, Metric, PageHeader } from "../components/UI";
import { useResource } from "../hooks";

interface DashboardData {
  active_businesses: number;
  expiring_businesses: number;
  expired_businesses: number;
  signups_7_days: number;
  revenue_30_days_santim: number;
  verification_24_hours: number;
  verification_success_rate: number;
  degraded_variants: number;
  open_security_events: number;
}

export function Dashboard() {
  const { data, error, loading, reload } = useResource(() => api.get<DashboardData>("/dashboard"));

  return (
    <>
      <PageHeader title="Overview" subtitle="Today across your platform" action={<button className="icon-button" onClick={reload}>↻</button>} />
      {loading && <Loading />}
      {error && <ErrorState error={error} onRetry={reload} />}
      {data && (
        <div className="stack">
          <Card className="hero-card">
            <span className="eyebrow">Revenue · 30 days</span>
            <strong className="hero-value">{(data.revenue_30_days_santim / 100).toLocaleString()} ETB</strong>
            <div className="hero-row">
              <Chip tone="good">{data.active_businesses} active</Chip>
              <Chip tone="warn">{data.expiring_businesses} expiring</Chip>
              <Chip tone="bad">{data.expired_businesses} expired</Chip>
            </div>
          </Card>
          <div className="metric-grid">
            <Metric label="Signups" value={data.signups_7_days} hint="last 7 days" />
            <Metric label="Verifications" value={data.verification_24_hours} hint="last 24 hours" />
            <Metric label="Success rate" value={`${data.verification_success_rate}%`} hint="verified" />
            <Metric label="Degraded" value={data.degraded_variants} hint="provider variants" />
            <Metric label="Security" value={data.open_security_events} hint="events · 24 hours" />
          </div>
          <Card>
            <strong>Platform pulse</strong>
            <div className="pulse">
              <span style={{ width: `${Math.min(100, data.verification_success_rate)}%` }} />
            </div>
            <small>Verification success across all providers in the last day.</small>
          </Card>
        </div>
      )}
    </>
  );
}

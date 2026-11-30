import { useEffect, useState, type ReactNode } from "react";
import * as authApi from "../api/auth";
import { ApiError, onSuccess, type SuccessInfo } from "../api/client";
import { useAuth } from "../AuthContext";
import { BottomSheet } from "./BottomSheet";
import { Button, Chip, ErrorState, Field } from "./UI";

export type ScreenId = "dashboard" | "businesses" | "subscriptions" | "payments" | "pricing" | "providers" | "accounts" | "security" | "ops" | "support";

const screens: { id: ScreenId; label: string; icon: string; group: string }[] = [
  { id: "dashboard", label: "Overview", icon: "◉", group: "Core" },
  { id: "businesses", label: "Businesses", icon: "▦", group: "Core" },
  { id: "subscriptions", label: "Subscriptions", icon: "◇", group: "Core" },
  { id: "payments", label: "Payment review", icon: "✓", group: "Core" },
  { id: "pricing", label: "Pricing", icon: "▤", group: "Platform" },
  { id: "providers", label: "Providers", icon: "⌁", group: "Platform" },
  { id: "accounts", label: "Platform accounts", icon: "▣", group: "Platform" },
  { id: "security", label: "Security", icon: "⚑", group: "Platform" },
  { id: "support", label: "Support lookup", icon: "⌕", group: "Platform" },
  { id: "ops", label: "Operations", icon: "⚙", group: "System" },
];

interface Props {
  screen: ScreenId;
  onNavigate: (screen: ScreenId) => void;
  children: ReactNode;
}

export function AppShell({ screen, onNavigate, children }: Props) {
  const { admin, stepUpPrompt, completeStepUp, cancelStepUp } = useAuth();
  const [menuOpen, setMenuOpen] = useState(false);
  const [toast, setToast] = useState<SuccessInfo | null>(null);
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const [stepError, setStepError] = useState<ApiError | null>(null);

  useEffect(() => onSuccess((info) => {
    setToast(info);
    window.setTimeout(() => setToast(null), 4200);
  }), []);

  async function submitStepUp() {
    setBusy(true);
    setStepError(null);
    try {
      const result = await authApi.stepUp(password, code);
      completeStepUp(result.step_up_token);
      setPassword("");
      setCode("");
    } catch (caught) {
      setStepError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  const current = screens.find((item) => item.id === screen) ?? screens[0];
  return (
    <div className="app-shell">
      <aside className="side-rail">
        <div className="rail-brand">SA</div>
        {screens.map((item) => (
          <button key={item.id} className={item.id === screen ? "active" : ""} onClick={() => onNavigate(item.id)} aria-label={item.label}>
            {item.icon}
          </button>
        ))}
      </aside>
      <header className="top-bar">
        <div>
          <span className="eyebrow">{current.group}</span>
          <strong>{current.label}</strong>
        </div>
        <Chip tone="brand">{admin?.role ?? "admin"}</Chip>
      </header>
      <main className="content">{children}</main>
      <nav className="bottom-nav">
        <button className={screen === "dashboard" ? "active" : ""} onClick={() => onNavigate("dashboard")}>
          <span>◉</span>Home
        </button>
        <button className={screen === "businesses" ? "active" : ""} onClick={() => onNavigate("businesses")}>
          <span>▦</span>Shops
        </button>
        <button className={screen === "payments" ? "active" : ""} onClick={() => onNavigate("payments")}>
          <span>✓</span>Review
        </button>
        <button className={menuOpen ? "active" : ""} onClick={() => setMenuOpen(true)}>
          <span>☰</span>More
        </button>
      </nav>

      <BottomSheet open={menuOpen} title="All sections" onClose={() => setMenuOpen(false)}>
        <div className="menu-grid">
          {screens.map((item) => (
            <button key={item.id} className={item.id === screen ? "active" : ""} onClick={() => { onNavigate(item.id); setMenuOpen(false); }}>
              <span>{item.icon}</span>
              {item.label}
            </button>
          ))}
        </div>
      </BottomSheet>

      <BottomSheet open={stepUpPrompt} title="Confirm it's you" onClose={cancelStepUp}>
        <div className="stack">
          <Field label="Password"><input type="password" value={password} onChange={(event) => setPassword(event.target.value)} /></Field>
          <Field label="Authenticator code"><input value={code} onChange={(event) => setCode(event.target.value.replace(/\D/g, "").slice(0, 6))} inputMode="numeric" /></Field>
          {stepError && <ErrorState error={stepError} />}
          <div className="button-row">
            <Button variant="ghost" onClick={cancelStepUp}>Cancel</Button>
            <Button disabled={busy || !password || code.length !== 6} onClick={submitStepUp}>{busy ? "Checking…" : "Confirm"}</Button>
          </div>
        </div>
      </BottomSheet>

      {toast && (
        <div className="toast">
          <strong>Audit recorded</strong>
          <span>{toast.method} {toast.path}</span>
          {toast.request_id && <small>Request ID: {toast.request_id}</small>}
        </div>
      )}
    </div>
  );
}

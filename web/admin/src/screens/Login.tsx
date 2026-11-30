import { useState, type FormEvent } from "react";
import * as authApi from "../api/auth";
import { ApiError } from "../api/client";
import { useAuth } from "../AuthContext";
import { Button, Card, Field } from "../components/UI";

type Mode = "login" | "setup" | "challenge" | "bootstrap";

export function Login() {
  const { setSession } = useAuth();
  const [mode, setMode] = useState<Mode>("login");
  const [phone, setPhone] = useState("");
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [code, setCode] = useState("");
  const [setupToken, setSetupToken] = useState("");
  const [challengeToken, setChallengeToken] = useState("");
  const [secret, setSecret] = useState("");
  const [uri, setUri] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<ApiError | null>(null);

  async function handleLogin(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const result = await authApi.login(phone, password);
      if (result.status === "totp_setup_required" && result.setup_token) {
        setSetupToken(result.setup_token);
        const start = await authApi.totpStart(result.setup_token);
        setSecret(start.secret);
        setUri(start.uri);
        setMode("setup");
      } else if (result.status === "totp_required" && result.challenge_token) {
        setChallengeToken(result.challenge_token);
        setMode("challenge");
      }
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  async function handleBootstrap(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await authApi.bootstrapAdmin(phone, name, password);
      await handleLoginAction();
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  async function handleLoginAction() {
    const result = await authApi.login(phone, password);
    if (result.status === "totp_setup_required" && result.setup_token) {
      const start = await authApi.totpStart(result.setup_token);
      setSetupToken(result.setup_token);
      setSecret(start.secret);
      setUri(start.uri);
      setMode("setup");
    } else if (result.status === "totp_required" && result.challenge_token) {
      setChallengeToken(result.challenge_token);
      setMode("challenge");
    }
  }

  async function handleVerify(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError(null);
    try {
      if (mode === "setup") await setSession(await authApi.totpVerify(setupToken, code));
      else await setSession(await authApi.totpLogin(challengeToken, code));
    } catch (caught) {
      setError(caught as ApiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="auth-screen">
      <div className="auth-glow" />
      <section className="auth-card">
        <div className="brand">
          <span className="brand-mark">SA</span>
          <div>
            <span className="eyebrow">Platform control</span>
            <h1>Sheto Ader</h1>
          </div>
        </div>
        <p className="auth-copy">Clean, fast admin for shops, payments and provider health.</p>

        {mode === "login" && (
          <form onSubmit={handleLogin} className="stack">
            <Field label="Admin phone"><input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+251..." inputMode="tel" autoComplete="username" /></Field>
            <Field label="Password"><input type="password" value={password} onChange={(e) => setPassword(e.target.value)} autoComplete="current-password" /></Field>
            <Button disabled={busy || !phone || !password}>{busy ? "Signing in…" : "Sign in"}</Button>
            <button type="button" className="text-button" onClick={() => setMode("bootstrap")}>First time? Create platform admin</button>
          </form>
        )}

        {mode === "bootstrap" && (
          <form onSubmit={handleBootstrap} className="stack">
            <Field label="Admin phone"><input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+251..." inputMode="tel" /></Field>
            <Field label="Name"><input value={name} onChange={(e) => setName(e.target.value)} /></Field>
            <Field label="Password"><input type="password" value={password} onChange={(e) => setPassword(e.target.value)} /></Field>
            <Button disabled={busy || !phone || !name || !password}>{busy ? "Creating…" : "Create admin"}</Button>
            <button type="button" className="text-button" onClick={() => setMode("login")}>Back to sign in</button>
          </form>
        )}

        {(mode === "setup" || mode === "challenge") && (
          <form onSubmit={handleVerify} className="stack">
            {mode === "setup" && (
              <Card className="totp-card">
                <strong>Scan this secret in your authenticator</strong>
                <code className="secret">{secret}</code>
                {uri && <a href={uri}>Open authenticator link</a>}
              </Card>
            )}
            <Field label="6-digit code">
              <input value={code} onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 6))} inputMode="numeric" autoFocus />
            </Field>
            <Button disabled={busy || code.length !== 6}>{busy ? "Verifying…" : "Verify and continue"}</Button>
          </form>
        )}

        {error && (
          <div className="auth-error">
            <strong>{error.code}</strong>
            <span>{error.message}</span>
            {error.request_id && <small>Request ID: {error.request_id}</small>}
          </div>
        )}
      </section>
    </main>
  );
}

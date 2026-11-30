import type { Admin, SessionTokens } from "../types";
import { request, saveSession } from "./client";

export interface LoginResult {
  status: "totp_setup_required" | "totp_required";
  setup_token?: string;
  challenge_token?: string;
}

export interface TOTPStart {
  secret: string;
  uri: string;
  period: number;
  digits: number;
}

export interface StepUpResult {
  step_up_token: string;
  expires_in: number;
}

export interface SessionRow {
  id: string;
  created_at: string;
  expires_at: string;
  rotated_at: string | null;
  revoked_at: string | null;
}

export function bootstrapAdmin(phone: string, name: string, password: string): Promise<Admin> {
  return request("/auth/bootstrap", { method: "POST", body: { phone, name, password, role: "super_admin" }, auth: false });
}

export function login(phone: string, password: string): Promise<LoginResult> {
  return request("/auth/login", { method: "POST", body: { phone, password }, auth: false });
}

export function totpStart(setupToken: string): Promise<TOTPStart> {
  return request("/auth/totp/start", {
    method: "POST",
    auth: false,
    stepUpToken: setupToken,
  });
}

export function totpVerify(setupToken: string, code: string): Promise<SessionTokens> {
  return request("/auth/totp/verify", {
    method: "POST",
    body: { code },
    auth: false,
    stepUpToken: setupToken,
  }).then((session) => {
    saveSession(session as SessionTokens);
    return session as SessionTokens;
  });
}

export function totpLogin(challengeToken: string, code: string): Promise<SessionTokens> {
  return request("/auth/totp/login", {
    method: "POST",
    body: { challenge_token: challengeToken, code },
    auth: false,
  }).then((session) => {
    saveSession(session as SessionTokens);
    return session as SessionTokens;
  });
}

export function stepUp(password: string, code: string): Promise<StepUpResult> {
  return request("/auth/step-up", { method: "POST", body: { password, code } });
}

export function me(): Promise<Admin> {
  return request("/me");
}

export function sessions(): Promise<{ items: SessionRow[] }> {
  return request("/auth/sessions");
}

export function revokeSession(id: string): Promise<null> {
  return request(`/auth/sessions/${id}`, { method: "DELETE" });
}

export async function logout(): Promise<void> {
  const raw = sessionStorage.getItem("sheto-admin-session");
  if (raw) {
    try {
      const session = JSON.parse(raw) as SessionTokens;
      await request("/auth/logout", { method: "POST", body: { refresh_token: session.refresh_token } });
    } catch {
      clearLocal();
    }
  }
  clearLocal();
}

function clearLocal(): void {
  saveSession(null);
}

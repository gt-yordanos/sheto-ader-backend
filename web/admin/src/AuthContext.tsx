import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import * as authApi from "./api/auth";
import { loadSession, saveSession } from "./api/client";
import type { Admin, SessionTokens } from "./types";

interface AuthContextValue {
  session: SessionTokens | null;
  admin: Admin | null;
  booting: boolean;
  stepUpToken: string | null;
  stepUpPrompt: boolean;
  setSession: (session: SessionTokens) => Promise<void>;
  requireStepUp: () => Promise<string>;
  completeStepUp: (token: string) => void;
  cancelStepUp: () => void;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setCurrentSession] = useState<SessionTokens | null>(() => loadSession());
  const [admin, setAdmin] = useState<Admin | null>(null);
  const [booting, setBooting] = useState(true);
  const [stepUpToken, setStepUpToken] = useState<string | null>(null);
  const [stepUpPrompt, setStepUpPrompt] = useState(false);
  const [pendingStepUp, setPendingStepUp] = useState<{
    resolve: (token: string) => void;
    reject: (error: Error) => void;
  } | null>(null);

  useEffect(() => {
    let active = true;
    const current = loadSession();
    if (!current) {
      setBooting(false);
      return;
    }
    authApi.me()
      .then((value) => {
        if (active) setAdmin(value);
      })
      .catch(() => {
        if (active) {
          saveSession(null);
          setCurrentSession(null);
        }
      })
      .finally(() => {
        if (active) setBooting(false);
      });
    return () => {
      active = false;
    };
  }, []);

  const setSession = useCallback(async (next: SessionTokens) => {
    saveSession(next);
    setCurrentSession(next);
    setStepUpToken(null);
    try {
      setAdmin(await authApi.me());
    } catch {
      setAdmin(null);
    }
  }, []);

  const requireStepUp = useCallback(() => {
    if (stepUpToken) return Promise.resolve(stepUpToken);
    return new Promise<string>((resolve, reject) => {
      setPendingStepUp({ resolve, reject });
      setStepUpPrompt(true);
    });
  }, [stepUpToken]);

  const completeStepUp = useCallback((token: string) => {
    setStepUpToken(token);
    setStepUpPrompt(false);
    pendingStepUp?.resolve(token);
    setPendingStepUp(null);
  }, [pendingStepUp]);

  const cancelStepUp = useCallback(() => {
    setStepUpPrompt(false);
    pendingStepUp?.reject(new Error("Step-up cancelled"));
    setPendingStepUp(null);
  }, [pendingStepUp]);

  const logout = useCallback(async () => {
    await authApi.logout();
    setCurrentSession(null);
    setAdmin(null);
    setStepUpToken(null);
  }, []);

  const value = useMemo(() => ({
    session, admin, booting, stepUpToken, stepUpPrompt,
    setSession, requireStepUp, completeStepUp, cancelStepUp, logout,
  }), [session, admin, booting, stepUpToken, stepUpPrompt, setSession, requireStepUp, completeStepUp, cancelStepUp, logout]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const value = useContext(AuthContext);
  if (!value) throw new Error("AuthProvider missing");
  return value;
}

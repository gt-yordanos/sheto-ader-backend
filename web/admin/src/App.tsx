import { useEffect, useState } from "react";
import { AppShell, type ScreenId } from "./components/AppShell";
import { Loading } from "./components/UI";
import { useAuth } from "./AuthContext";
import { Accounts } from "./screens/Accounts";
import { Businesses } from "./screens/Businesses";
import { Dashboard } from "./screens/Dashboard";
import { Login } from "./screens/Login";
import { Ops } from "./screens/Ops";
import { Payments } from "./screens/Payments";
import { Pricing } from "./screens/Pricing";
import { Providers } from "./screens/Providers";
import { Security } from "./screens/Security";
import { Subscriptions } from "./screens/Subscriptions";
import { Support } from "./screens/Support";

const validScreens: ScreenId[] = [
  "dashboard", "businesses", "subscriptions", "payments", "pricing",
  "providers", "accounts", "security", "ops", "support",
];

function screenFromHash(): ScreenId {
  const value = window.location.hash.replace("#/", "") as ScreenId;
  return validScreens.includes(value) ? value : "dashboard";
}

export function App() {
  const { session, booting } = useAuth();
  const [screen, setScreen] = useState<ScreenId>(screenFromHash);

  useEffect(() => {
    const onHash = () => setScreen(screenFromHash());
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  if (booting) return <Loading />;
  if (!session) return <Login />;

  const navigate = (next: ScreenId) => {
    window.location.hash = `/${next}`;
    setScreen(next);
    window.scrollTo({ top: 0, behavior: "smooth" });
  };

  return (
    <AppShell screen={screen} onNavigate={navigate}>
      {screen === "dashboard" && <Dashboard />}
      {screen === "businesses" && <Businesses />}
      {screen === "subscriptions" && <Subscriptions />}
      {screen === "payments" && <Payments />}
      {screen === "pricing" && <Pricing />}
      {screen === "providers" && <Providers />}
      {screen === "accounts" && <Accounts />}
      {screen === "security" && <Security />}
      {screen === "ops" && <Ops />}
      {screen === "support" && <Support />}
    </AppShell>
  );
}

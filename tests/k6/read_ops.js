import http from "k6/http";
import { check } from "k6";

const base = __ENV.BASE_URL || "http://api:8080";
const headers = { "Content-Type": "application/json" };

export const options = {
  vus: Number(__ENV.K6_VUS || 10),
  duration: __ENV.K6_DURATION || "30s",
  setupTimeout: "180s",
  thresholds: {
    http_req_failed: ["rate<0.01"],
    "http_req_duration{endpoint:report}": ["p(95)<2000"],
  },
};

export function setup() {
  const deviceId = "0199f000-0000-7000-8000-000000000009";
  const phone = `+2517${String(Date.now()).slice(-8)}`;
  const register = http.post(
    `${base}/v1/auth/register`,
    JSON.stringify({
      phone,
      password: "Passw0rd!",
      name: "Read Owner",
      business_name: "Read Shop",
      business_type: "shop",
      device_id: deviceId,
      platform: "android",
      app_version: "1.0.0",
    }),
    { headers, tags: { endpoint: "register" } },
  );
  check(register, { "seed register": (r) => r.status === 201 });
  if (register.status !== 201) {
    throw new Error(`seed register ${register.status}: ${register.body}`);
  }
  const login = http.post(
    `${base}/v1/auth/login`,
    JSON.stringify({ phone, password: "Passw0rd!", device_id: deviceId, platform: "android", app_version: "1.0.0" }),
    { headers, tags: { endpoint: "login" } },
  );
  check(login, { "seed login": (r) => r.status === 200 });
  if (login.status !== 200) {
    throw new Error(`seed login ${login.status}: ${login.body}`);
  }
  const token = login.json("tokens.access_token");
  const accounts = http.get(`${base}/v1/money-accounts`, {
    headers: { Authorization: `Bearer ${token}` },
    tags: { endpoint: "accounts" },
  });
  check(accounts, { "seed accounts": (r) => r.status === 200 });
  return { token, date: new Date().toISOString().slice(0, 10) };
}

export default function (data) {
  const report = http.get(`${base}/v1/reports/day?date=${data.date}`, {
    headers: { Authorization: `Bearer ${data.token}` },
    tags: { endpoint: "report" },
  });
  check(report, { "report ok": (r) => r.status === 200 });
}

import http from "k6/http";
import { check } from "k6";

const base = "http://api:8080";
const headers = { "Content-Type": "application/json" };

export const options = {
  vus: Number(__ENV.K6_VUS || 10),
  duration: __ENV.K6_DURATION || "30s",
  thresholds: {
    "http_req_duration{endpoint:sale}": ["p(95)<150"],
    "http_req_duration{endpoint:report}": ["p(95)<150"],
  },
};

export function setup() {
  const deviceId = "0199f000-0000-7000-8000-000000000001";
  const phone = `+2519${String(Date.now()).slice(-8)}`;
  const registerBody = JSON.stringify({
    phone,
    password: "Passw0rd!",
    name: "Perf Owner",
    business_name: "Perf Shop",
    business_type: "shop",
    device_id: deviceId,
    platform: "android",
    app_version: "1.0.0",
  });
  const loginBody = JSON.stringify({
    phone,
    password: "Passw0rd!",
    device_id: deviceId,
    platform: "android",
    app_version: "1.0.0",
  });

  const register = http.post(`${base}/v1/auth/register`, registerBody, { headers });
  check(register, { "setup register": (r) => r.status === 201 });
  if (register.status !== 201) {
    throw new Error(`register ${register.status}: ${register.body}`);
  }

  const login = http.post(`${base}/v1/auth/login`, loginBody, { headers });
  check(login, { "setup login": (r) => r.status === 200 });
  if (login.status !== 200) {
    throw new Error(`login ${login.status}: ${login.body}`);
  }

  const token = login.json("tokens.access_token");
  const authHeaders = { Authorization: `Bearer ${token}` };
  const accounts = http.get(`${base}/v1/money-accounts`, { headers: authHeaders });
  check(accounts, { "setup accounts": (r) => r.status === 200 });
  const cash = accounts.json("accounts").find((account) => account.kind === "cash");

  return {
    token,
    cashID: cash.id,
    date: new Date().toISOString().slice(0, 10),
  };
}

export default function (data) {
  const authHeaders = {
    "Content-Type": "application/json",
    Authorization: `Bearer ${data.token}`,
  };
  const suffix = `${String(__VU).padStart(4, "0")}${String(__ITER).padStart(8, "0")}`;
  const saleID = `00000000-0000-4000-8000-${suffix.padStart(12, "0")}`;
  const sale = http.post(
    `${base}/v1/sales`,
    JSON.stringify({
      id: saleID,
      total_santim: 100,
      payments: [{ method: "cash", money_account_id: data.cashID, amount_santim: 100 }],
    }),
    { headers: authHeaders, tags: { endpoint: "sale" } },
  );
  check(sale, { "sale created": (r) => r.status === 201 || r.status === 200 });

  const report = http.get(`${base}/v1/reports/day?date=${data.date}`, {
    headers: { Authorization: `Bearer ${data.token}` },
    tags: { endpoint: "report" },
  });
  check(report, { "day report": (r) => r.status === 200 });
}

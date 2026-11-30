import http from "k6/http";
import { check } from "k6";

const base = __ENV.BASE_URL || "http://api:8080";
const headers = { "Content-Type": "application/json" };

export const options = {
  vus: Number(__ENV.K6_VUS || 100),
  duration: __ENV.K6_DURATION || "30s",
  thresholds: {
    "http_reqs{endpoint:register}": ["rate>0"],
    "http_reqs{endpoint:login}": ["rate>0"],
    "http_reqs{endpoint:accounts}": ["rate>0"],
    "http_reqs{endpoint:sale}": ["rate>0"],
    "http_reqs{endpoint:report}": ["rate>0"],
    "http_req_duration{endpoint:register}": ["p(95)<5000"],
    "http_req_duration{endpoint:login}": ["p(95)<5000"],
    "http_req_duration{endpoint:accounts}": ["p(95)<5000"],
    "http_req_duration{endpoint:sale}": ["p(95)<5000"],
    "http_req_duration{endpoint:report}": ["p(95)<5000"],
  },
};

function authHeaders(token) {
  return { "Content-Type": "application/json", Authorization: `Bearer ${token}` };
}

export function setup() {
  const deviceId = "0199f000-0000-7000-8000-000000000001";
  const phone = `+2517${String(Date.now()).slice(-8)}`;
  const body = JSON.stringify({
    phone,
    password: "Passw0rd!",
    name: "Seed Owner",
    business_name: "Seed Shop",
    business_type: "shop",
    device_id: deviceId,
    platform: "android",
    app_version: "1.0.0",
  });
  const register = http.post(`${base}/v1/auth/register`, body, { headers, tags: { endpoint: "register" } });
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
  return {
    date: new Date().toISOString().slice(0, 10),
    runSalt: String(Date.now()).slice(-4),
  };
}

export default function (data) {
  const vu = String(__VU).padStart(3, "0");
  const iteration = String(__ITER % 100000).padStart(5, "0");
  const suffix = `${data.runSalt}${vu}${iteration}`;
  const phone = `+2519${vu}${iteration}`;
  const deviceId = `0199f000-0000-7000-8000-${suffix}`;
  const saleId = `00000000-0000-4000-8000-${suffix}`;

  const register = http.post(
    `${base}/v1/auth/register`,
    JSON.stringify({
      phone,
      password: "Passw0rd!",
      name: `Load Owner ${__VU}`,
      business_name: `Load Shop ${__VU}`,
      business_type: "shop",
      device_id: deviceId,
      platform: "android",
      app_version: "1.0.0",
    }),
    { headers, tags: { endpoint: "register" } },
  );
  check(register, { "register ok": (r) => r.status === 201 || r.status === 409 });

  const login = http.post(
    `${base}/v1/auth/login`,
    JSON.stringify({ phone, password: "Passw0rd!", device_id: deviceId, platform: "android", app_version: "1.0.0" }),
    { headers, tags: { endpoint: "login" } },
  );
  check(login, { "login ok": (r) => r.status === 200 });
  if (login.status !== 200) {
    return;
  }
  const token = login.json("tokens.access_token");

  const accounts = http.get(`${base}/v1/money-accounts`, {
    headers: authHeaders(token),
    tags: { endpoint: "accounts" },
  });
  check(accounts, { "accounts ok": (r) => r.status === 200 });
  const cash = accounts.json("accounts").find((account) => account.kind === "cash");
  if (!cash) {
    return;
  }

  const sale = http.post(
    `${base}/v1/sales`,
    JSON.stringify({
      id: saleId,
      total_santim: 100,
      payments: [{ method: "cash", money_account_id: cash.id, amount_santim: 100 }],
    }),
    { headers: authHeaders(token), tags: { endpoint: "sale" } },
  );
  check(sale, { "sale ok": (r) => r.status === 201 || r.status === 200 });

  const report = http.get(`${base}/v1/reports/day?date=${data.date}`, {
    headers: authHeaders(token),
    tags: { endpoint: "report" },
  });
  check(report, { "report ok": (r) => r.status === 200 });
}

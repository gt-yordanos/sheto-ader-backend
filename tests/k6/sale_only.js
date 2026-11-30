import http from "k6/http";
import { check } from "k6";

const base = __ENV.BASE_URL || "http://api:8080";
const headers = { "Content-Type": "application/json" };
const totalVus = Number(__ENV.K6_VUS || 10);

export const options = {
  vus: totalVus,
  duration: __ENV.K6_DURATION || "30s",
  setupTimeout: "600s",
  thresholds: {
    http_req_failed: ["rate<0.01"],
    "http_reqs{endpoint:sale}": ["rate>0"],
    "http_req_duration{endpoint:sale}": ["p(95)<5000"],
  },
};

function authHeaders(token) {
  return { "Content-Type": "application/json", Authorization: `Bearer ${token}` };
}

export function setup() {
  const users = [];
  const salt = String(Date.now()).slice(-4);
  const phoneSalt = salt.slice(-2);
  for (let i = 1; i <= totalVus; i++) {
    const tag = `${String(totalVus).padStart(3, "0")}${String(i).padStart(5, "0")}${salt}`;
    const phone = `+2519${String(totalVus).padStart(3, "0")}${String(i).padStart(3, "0")}${phoneSalt}`;
    const deviceId = `0199f000-0000-7000-8000-${tag}`;
    const register = http.post(
      `${base}/v1/auth/register`,
      JSON.stringify({
        phone,
        password: "Passw0rd!",
        name: `Sale Owner ${i}`,
        business_name: `Sale Shop ${i}`,
        business_type: "shop",
        device_id: deviceId,
        platform: "android",
        app_version: "1.0.0",
      }),
      { headers, tags: { endpoint: "setup_register" } },
    );
    if (register.status !== 201) {
      throw new Error(`setup register ${i}: ${register.status} ${register.body}`);
    }
    const login = http.post(
      `${base}/v1/auth/login`,
      JSON.stringify({ phone, password: "Passw0rd!", device_id: deviceId, platform: "android", app_version: "1.0.0" }),
      { headers, tags: { endpoint: "setup_login" } },
    );
    if (login.status !== 200) {
      throw new Error(`setup login ${i}: ${login.status} ${login.body}`);
    }
    const token = login.json("tokens.access_token");
    const accounts = http.get(`${base}/v1/money-accounts`, {
      headers: authHeaders(token),
      tags: { endpoint: "setup_accounts" },
    });
    if (accounts.status !== 200) {
      throw new Error(`setup accounts ${i}: ${accounts.status} ${accounts.body}`);
    }
    const cash = accounts.json("accounts").find((account) => account.kind === "cash");
    if (!cash) {
      throw new Error(`setup cash account missing for ${i}`);
    }
    users.push({ token, accountId: cash.id, salt });
  }
  return users;
}

export default function (users) {
  const user = users[__VU - 1];
  const saleId = `00000000-0000-4000-8000-${user.salt}${String(__VU).padStart(3, "0")}${String(__ITER % 100000).padStart(5, "0")}`;
  const sale = http.post(
    `${base}/v1/sales`,
    JSON.stringify({
      id: saleId,
      total_santim: 100,
      payments: [{ method: "cash", money_account_id: user.accountId, amount_santim: 100 }],
    }),
    { headers: authHeaders(user.token), tags: { endpoint: "sale" } },
  );
  check(sale, { "sale ok": (r) => r.status === 201 || r.status === 200 });
}

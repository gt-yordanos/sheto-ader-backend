import http from "k6/http";
import { check } from "k6";

export const options = {
  vus: 10,
  duration: "30s",
};

export default function () {
  const response = http.get("http://api:8080/healthz");
  check(response, {
    "healthz returns 200": (r) => r.status === 200,
  });
}

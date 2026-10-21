// Oversell race: 2,000 virtual users try to buy from 20 low-stock SKUs at
// one store at the same instant.
//
// Every VU signs in and saves an address first, then waits for a shared
// start time, so all orders hit the reservation path together. Setup waits
// until no earlier holds remain on the chosen SKUs (a previous run's holds
// are released by the payment timeout), then sets each SKU to exactly 5
// units: 100 in total, so at most 100 orders may reserve.
// The buyers' view is checked by a threshold (orders_reserved <= 100);
// teardown checks inventory's own numbers:
//   - reserved never exceeds what was available (zero oversell)
//   - reserved and available are never negative
//   - inventory reconciles: reserved == units in ACTIVE holds (no phantom holds)
//
//   make load            (runs this inside the compose network)

import http from "k6/http";
import { check, fail, sleep } from "k6";
import { Counter } from "k6/metrics";

const GW = __ENV.GATEWAY || "http://gateway:8080";
const STORE = __ENV.STORE || "blr-jayanagar";
const HOME = { lat: 12.9293, lng: 77.5824 }; // Jayanagar 4th Block, served by STORE
const VUS = Number(__ENV.VUS || 2000);
const SKU_COUNT = 20;
const STOCK_PER_SKU = 5;
const RUN = `${Date.now().toString(36)}`;

export const options = {
  scenarios: {
    race: { executor: "per-vu-iterations", vus: VUS, iterations: 1, maxDuration: "10m" },
  },
  setupTimeout: "6m",
  teardownTimeout: "3m",
  thresholds: {
    oversold_units: ["count==0"],
    orders_reserved: [`count<=${SKU_COUNT * STOCK_PER_SKU}`],
    negative_stock_rows: ["count==0"],
    hold_mismatches: ["count==0"],
    checks: ["rate>0.98"],
  },
  summaryTrendStats: ["avg", "p(50)", "p(95)", "p(99)", "max"],
};

const reserved = new Counter("orders_reserved");
const rejected = new Counter("orders_rejected_out_of_stock");
const unresolved = new Counter("orders_unresolved");
const oversold = new Counter("oversold_units");
const negative = new Counter("negative_stock_rows");
const mismatches = new Counter("hold_mismatches");

const JSON_HEADERS = { headers: { "Content-Type": "application/json" } };
const auth = (token, extra = {}) => ({ headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json", ...extra } });

function login(email) {
  const otp = http.post(`${GW}/v1/auth/otp`, JSON.stringify({ email }), JSON_HEADERS);
  if (otp.status !== 200) fail(`otp ${otp.status} ${otp.body}`);
  const res = http.post(`${GW}/v1/auth/verify`, JSON.stringify({ email, code: otp.json("dev_code") }), JSON_HEADERS);
  if (res.status !== 200) fail(`verify ${res.status} ${res.body}`);
  return res.json("access_token");
}

function levels(staff) {
  const res = http.get(`${GW}/v1/ops/stores/${STORE}/inventory`, auth(staff));
  if (res.status !== 200) fail(`levels ${res.status}`);
  const m = {};
  for (const l of res.json("items")) m[l.product_id] = l;
  return m;
}

export function setup() {
  const staff = login("ops@squirtle.dev");
  const products = http.get(`${GW}/v1/products?category=snacks-munchies`).json("products")
    .concat(http.get(`${GW}/v1/products?category=cold-drinks-juices`).json("products"));
  const skus = products.slice(0, SKU_COUNT).map((p) => p.id);
  if (skus.length !== SKU_COUNT) fail(`need ${SKU_COUNT} SKUs, found ${skus.length}`);

  // Wait for holds from earlier runs to clear, so supply is exactly what we set.
  let before = levels(staff);
  for (let i = 0; skus.some((s) => (before[s]?.reserved ?? 0) > 0); i++) {
    if (i >= 60) fail("earlier holds on the race SKUs did not clear within 5 minutes");
    if (i === 0) console.log("waiting for holds from an earlier run to be released (payment timeout)…");
    sleep(5);
    before = levels(staff);
  }
  // Pin each SKU to exactly STOCK_PER_SKU units on hand (none reserved).
  for (const sku of skus) {
    const lvl = before[sku] || { available: 0, reserved: 0 };
    const delta = STOCK_PER_SKU - lvl.available;
    if (delta !== 0) {
      const r = http.post(`${GW}/v1/ops/stores/${STORE}/inventory/${sku}/adjust`, JSON.stringify({ delta, reason: "k6 race setup" }), auth(staff));
      if (r.status !== 200) fail(`adjust ${sku}: ${r.status} ${r.body}`);
    }
  }
  const pinned = levels(staff);
  const baseline = {};
  for (const sku of skus) baseline[sku] = { reserved: pinned[sku].reserved, available: pinned[sku].available };

  // Everyone fires at the same moment, after giving every VU time to sign in.
  const raceAt = Date.now() + Number(__ENV.LOGIN_WINDOW_S || 120) * 1000;
  console.log(`race of ${VUS} buyers for ${SKU_COUNT} SKUs x ${STOCK_PER_SKU} units at ${new Date(raceAt).toISOString()}`);
  return { staff, skus, baseline, raceAt };
}

export default function (data) {
  const email = `k6-${RUN}-${__VU}@example.com`;
  const token = login(email);
  const addr = http.post(`${GW}/v1/me/addresses`, JSON.stringify({ label: "Home", line: `Load test flat ${__VU}`, lat: HOME.lat, lng: HOME.lng }),
    auth(token, { "Idempotency-Key": `addr-${RUN}-${__VU}` }));
  check(addr, { "address created": (r) => r.status === 201 });

  const wait = (data.raceAt - Date.now()) / 1000;
  if (wait > 0) sleep(wait);

  const sku = data.skus[__VU % data.skus.length];
  const res = http.post(`${GW}/v1/orders`, JSON.stringify({ store_id: STORE, address_id: addr.json("id"), items: [{ product_id: sku, qty: 1 }] }),
    auth(token, { "Idempotency-Key": `order-${RUN}-${__VU}` }));
  if (!check(res, { "order accepted": (r) => r.status === 201 })) {
    console.warn(`order rejected: ${res.status} ${res.body}`);
    return;
  }

  // The saga reserves asynchronously; wait for its verdict.
  const id = res.json("id");
  for (let i = 0; i < 90; i++) {
    sleep(1);
    const o = http.get(`${GW}/v1/orders/${id}`, auth(token));
    if (o.status !== 200) continue;
    const st = o.json("status");
    if (st === "STOCK_RESERVED" || st === "PAYMENT_PENDING") {
      reserved.add(1, { sku });
      return;
    }
    if (st === "CANCELLED") {
      check(o, { "rejection reason is out_of_stock": (r) => r.json("cancel_reason") === "out_of_stock" });
      rejected.add(1);
      return;
    }
  }
  unresolved.add(1);
}

export function teardown(data) {
  const after = levels(data.staff);
  let held = 0;
  for (const sku of data.skus) {
    const base = data.baseline[sku];
    const lvl = after[sku];
    const newlyReserved = lvl.reserved - base.reserved;
    held += newlyReserved;
    if (lvl.reserved < 0 || lvl.available < 0 || lvl.on_hand < 0) negative.add(1);
    if (newlyReserved > base.available) oversold.add(newlyReserved - base.available);
    if (lvl.reserved > lvl.on_hand) oversold.add(lvl.reserved - lvl.on_hand);
    console.log(`${sku.padEnd(28)} available before=${base.available} reserved now=+${newlyReserved} available now=${lvl.available}`);
  }
  const rec = http.get(`${GW}/v1/ops/inventory/reconcile`, auth(data.staff)).json();
  if (!rec.ok) {
    mismatches.add(Math.max(1, (rec.stock_mismatches || []).length));
    console.error(`reconcile: ${JSON.stringify(rec)}`);
  }
  console.log(`units held by this run: ${held} (max possible ${SKU_COUNT * STOCK_PER_SKU}); reconcile ok: ${rec.ok}`);
}

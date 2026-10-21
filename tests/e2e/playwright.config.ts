import { defineConfig, devices } from "@playwright/test";

// The suite runs against a running stack (`make up`): the customer app on
// :3000, the ops console on :3001 and the gateway on :8080.
export default defineConfig({
  testDir: "./specs",
  timeout: 240_000,
  expect: { timeout: 20_000 },
  fullyParallel: false,
  retries: process.env.CI ? 1 : 0,
  reporter: [["list"], ["html", { open: "never" }]],
  use: {
    ...devices["Desktop Chrome"],
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    video: "retain-on-failure",
  },
});

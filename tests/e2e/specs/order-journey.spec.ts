import { expect, test, type Page } from "@playwright/test";

const CUSTOMER = process.env.CUSTOMER_URL ?? "http://localhost:3000";
const OPS = process.env.OPS_URL ?? "http://localhost:3001";

// One real order, end to end, across both apps and all nine services:
// browse → cart → checkout → pay, then the store and rider simulators take over:
// pick → pack → rider assigned (delivery code) → on the way → delivered.
test("an order goes from the shelf to the customer's door", async ({ browser }) => {
  const customer = await (await browser.newContext()).newPage();
  const ops = await (await browser.newContext()).newPage();
  const email = `e2e-${Date.now()}@example.com`;

  await test.step("customer picks a location and browses", async () => {
    await customer.goto(CUSTOMER);
    await customer.getByRole("dialog").getByText("Indiranagar, 100 Feet Road").click();
    await expect(customer.getByText(/Delivery in \d+ minutes/)).toBeVisible();
    await expect(customer.getByRole("heading", { name: "Shop by category" })).toBeVisible();
  });

  await test.step("adding to cart asks the customer to sign in, then adds", async () => {
    // Any two products in stock (sold-out ones have a disabled ADD button).
    const addButtons = customer.getByRole("button", { name: /^Add .+ to cart$/ }).and(customer.locator(":enabled"));
    await addButtons.first().click();
    await signInCustomer(customer, email);
    await expect(customer.getByRole("button", { name: /Cart, 1 item/ })).toBeVisible();
    await addButtons.first().click(); // the first one is now a stepper, so this is a different product
    await expect(customer.getByRole("button", { name: /Cart, 2 items/ })).toBeVisible();
  });

  let orderId = "";
  await test.step("checkout with a new address", async () => {
    await customer.getByRole("button", { name: /Cart, 2 items/ }).click();
    await customer.getByRole("button", { name: /Proceed/ }).click();
    await expect(customer).toHaveURL(/\/checkout$/);
    await customer.getByRole("button", { name: "Add new" }).click();
    await customer.getByLabel("Flat, building, street").fill("Flat 7C, E2E Towers, 100 Feet Road");
    await customer.getByRole("button", { name: "Save address" }).click();
    await customer.getByRole("button", { name: /Place order/ }).click();
    await expect(customer).toHaveURL(/\/orders\/[0-9a-f-]{36}$/);
    orderId = customer.url().split("/").pop()!;
  });

  await test.step("pay on the sandbox page; the saga hands the order to the store", async () => {
    await customer.getByRole("link", { name: /^Pay ₹/ }).click();
    await customer.getByRole("button", { name: "Pay successfully" }).click();
    await expect(customer.getByRole("heading", { name: "Picking your items" })).toBeVisible({ timeout: 45_000 });
  });

  await test.step("the store picks and packs on its own; the ops console shows it moving", async () => {
    await signInOps(ops);
    await chooseStore(ops, "Indiranagar");
    // Nobody clicks anything: the order passes through the store floor by itself.
    await expect(customer.getByText("Your delivery partner")).toBeVisible({ timeout: 90_000 });
  });

  let code = "";
  await test.step("a rider is assigned and the customer gets a delivery code", async () => {
    const box = customer.getByRole("region", { name: "Delivery code" });
    await expect(box).toBeVisible({ timeout: 30_000 });
    code = (await box.locator("b").innerText()).trim();
    expect(code).toMatch(/^\d{4}$/);
  });

  await test.step("the rider leaves and the order is delivered on arrival", async () => {
    await expect(customer.getByRole("heading", { name: "On the way" })).toBeVisible({ timeout: 60_000 });
    await expect(customer.getByRole("heading", { name: "Delivered" })).toBeVisible({ timeout: 120_000 });
  });
});

async function signInCustomer(page: Page, email: string) {
  const dialog = page.getByRole("dialog");
  await dialog.getByPlaceholder("you@example.com").fill(email);
  await dialog.getByRole("button", { name: "Send code" }).click();
  await dialog.getByText(/Dev mode: your code is/).click();
  await dialog.getByRole("button", { name: "Verify and continue" }).click();
  await expect(dialog).toBeHidden();
}

async function signInOps(page: Page) {
  await page.goto(OPS);
  await page.getByRole("button", { name: "Send code" }).click();
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Store floor" })).toBeVisible();
}

async function chooseStore(page: Page, name: string) {
  await page.getByRole("combobox", { name: "Store" }).click();
  await page.getByRole("option", { name: new RegExp(name) }).click();
}

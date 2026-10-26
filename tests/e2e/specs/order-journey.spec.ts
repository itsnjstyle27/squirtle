import { expect, test, type Page } from "@playwright/test";

const CUSTOMER = process.env.CUSTOMER_URL ?? "http://localhost:3000";
const OPS = process.env.OPS_URL ?? "http://localhost:3001";

// One real order, end to end, across both apps and all nine services, with
// every store and rider step done by hand:
// browse → cart → checkout (address, tip, instruction) → pay → pick → pack →
// rider app (pick up, delivery code) → delivered → rating.
test("an order goes from the shelf to the customer's door", async ({ browser }) => {
  const customer = await (await browser.newContext()).newPage();
  const ops = await (await browser.newContext()).newPage();
  const email = `e2e-${Date.now()}@example.com`;

  await test.step("customer picks a location and browses", async () => {
    await customer.goto(CUSTOMER);
    await customer.getByRole("dialog").getByText("Indiranagar, 100 Feet Road").click();
    await expect(customer.getByText(/Delivery in \d+ minutes/)).toBeVisible();
    await expect(customer.getByRole("heading", { name: "Grocery & Kitchen" })).toBeVisible();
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
  await test.step("checkout: address, tip and instructions, then pay online", async () => {
    await customer.getByRole("button", { name: /Cart, 2 items/ }).click();
    await customer.getByRole("button", { name: /Proceed/ }).click();
    await expect(customer).toHaveURL(/\/checkout$/);
    await expect(customer.getByRole("heading", { name: "Bill details" })).toBeVisible();

    await customer.getByRole("button", { name: "Add", exact: true }).click();
    const form = customer.getByRole("dialog");
    await form.getByLabel(/Flat \/ House no/).fill("Flat 7C, E2E Towers");
    await form.getByLabel(/Nearby landmark/).fill("Opposite the park");
    await form.getByRole("button", { name: "Save address" }).click();
    await expect(customer.getByText("Delivering to Home")).toBeVisible();

    await customer.getByRole("button", { name: "Avoid ringing the bell" }).click();
    await customer.getByRole("button", { name: "₹20", exact: true }).click();
    await expect(customer.getByText("Tip for your rider")).toBeVisible();

    await customer.getByRole("button", { name: /Proceed to pay/ }).click();
    // Straight from checkout, the order page opens the payment page.
    await expect(customer).toHaveURL(/\/pay\/[0-9a-f-]{36}$/, { timeout: 30_000 });
    await customer.getByRole("button", { name: "Pay successfully" }).click();
    await expect(customer).toHaveURL(/\/orders\/[0-9a-f-]{36}$/);
    orderId = customer.url().split("/").pop()!;
    await expect(customer.getByRole("heading", { name: "Packing your order" })).toBeVisible({ timeout: 45_000 });
  });

  const short = `#${orderId.slice(-6).toUpperCase()}`;
  await test.step("staff picks and packs the order", async () => {
    await signInOps(ops);
    await ops.getByRole("button", { name: new RegExp(short) }).click();
    await ops.getByRole("button", { name: "Start picking" }).click();
    const pickAll = ops.getByRole("button", { name: "All", exact: true });
    await expect(pickAll.first()).toBeVisible();
    const lines = await pickAll.count();
    for (let i = 0; i < lines; i++) {
      await pickAll.nth(i).click();
      await expect(ops.getByText("Picked", { exact: true })).toHaveCount(i + 1);
    }
    await ops.getByRole("button", { name: "Finish picking" }).click();
    await ops.getByRole("button", { name: "Pack order" }).click();
    await expect(ops.getByText(/will pick this up/)).toBeVisible({ timeout: 30_000 });
  });

  let code = "";
  await test.step("the assigned rider picks it up and the customer gets a delivery code", async () => {
    await ops.goto(`${OPS}/rider`);
    await chooseStore(ops, "Indiranagar");
    await ops.getByRole("button", { name: new RegExp(short) }).click();
    await ops.getByRole("button", { name: /Picked up, start trip/ }).click();

    await expect(customer.getByText("Your delivery partner")).toBeVisible({ timeout: 30_000 });
    await expect(customer.getByRole("heading", { name: "On the way" })).toBeVisible({ timeout: 30_000 });
    const box = customer.getByRole("region", { name: "Delivery code" });
    code = (await box.locator("b").innerText()).trim();
    expect(code).toMatch(/^\d{4}$/);
  });

  await test.step("the rider hands over with the code; the customer rates the order", async () => {
    await ops.getByLabel("Customer's delivery code").fill(code);
    await ops.getByRole("button", { name: /Hand over the order/ }).click();
    await expect(customer.getByRole("heading", { name: "Delivered" })).toBeVisible({ timeout: 30_000 });

    await customer.getByRole("radiogroup", { name: "Rate your order" }).getByRole("radio", { name: "5 stars" }).click();
    await customer.getByRole("button", { name: "Submit rating" }).click();
    await expect(customer.getByText("You rated this order")).toBeVisible();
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

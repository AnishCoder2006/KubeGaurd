import { expect, test, type Page } from "@playwright/test";
import { McpSession } from "./mcp";

// End-to-end: a real gateway (in-cluster, through port-forwards), this console, and an agent.
//   CONSOLE_URL            console (default http://localhost:3001)
//   GATEWAY_MCP_URL        gateway agent endpoint (default http://localhost:8080/mcp)
//   KUBEGUARD_APPROVER_KEY approver key (signs in to the console)
//   KUBEGUARD_AGENT_KEY    operator agent key (plays the agent)

const approverKey = (process.env.KUBEGUARD_APPROVER_KEY ?? "").trim();
const agentKey = (process.env.KUBEGUARD_AGENT_KEY ?? "").trim();
const mcpUrl = process.env.GATEWAY_MCP_URL ?? "http://localhost:8080/mcp";

test.beforeAll(() => {
  if (!approverKey || !agentKey) throw new Error("set KUBEGUARD_APPROVER_KEY and KUBEGUARD_AGENT_KEY");
});

async function signIn(page: Page) {
  await page.goto("/login");
  await page.getByLabel("Approver key").fill(approverKey);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
}

test("the landing page leads to sign-in", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toContainText("AI agents on Kubernetes");
  await page.getByRole("link", { name: "Sign in to the console" }).first().click();
  await expect(page).toHaveURL(/\/login$/);
});

test("pages need a session, agent keys can't sign in, and the CSP is strict", async ({ page, request }) => {
  const res = await page.goto("/overview");
  expect(page.url()).toContain("/login");
  const csp = res?.headers()["content-security-policy"] ?? "";
  expect(csp).toContain("frame-ancestors 'none'");
  expect(csp).toMatch(/script-src 'self' 'nonce-[^']+' 'strict-dynamic'/);
  expect(csp).not.toMatch(/script-src[^;]*unsafe-inline/);
  expect(csp).toMatch(/style-src-elem 'self' 'nonce-[^']+'/); // style attributes only are inline (Motion)
  expect((await request.get("/api/events")).status()).toBe(401);

  await page.getByLabel("Approver key").fill(agentKey);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByText("Not an approver key")).toBeVisible();
});

test("an agent's risky write is held, approved in the console, run once, and shows up live", async ({ page, context }) => {
  await signIn(page);
  await expect(page.getByTestId("stats")).toBeVisible();

  // Live activity open in a second tab before the agent acts.
  const live = await context.newPage();
  await live.goto("/activity");
  await expect(live.getByTestId("stream-state")).toHaveAttribute("data-state", "live");

  // The agent reads events (untrusted output: its session is now tainted), then asks for a write.
  const agent = await new McpSession(mcpUrl, agentKey).connect();
  let id = "";
  try {
    expect((await agent.call("events_list", { namespace: "sandbox" })).isError).toBe(false);
    const manifest = [
      "apiVersion: v1",
      "kind: ConfigMap",
      "metadata: { name: kg-console-e2e, namespace: sandbox }",
      `data: { run: "${Date.now()}" }`,
    ].join("\n");
    const args = { resource: manifest };
    const held = await agent.call("resources_create_or_update", args);
    expect(held.text).toMatch(/^kubeguard: approval required: /);
    id = /approvals\/([0-9a-f]+)/.exec(held.text)?.[1] ?? "";
    expect(id).toBeTruthy();

    // The held call appears in the live feed without a reload.
    await expect(live.locator('tr[data-outcome="approval-required"][data-rule="approve-tainted-writes"]').first()).toBeVisible();

    // The approver opens it: the rule, the target and the dry-run diff are there.
    await page.goto(`/approvals/${id}`);
    await expect(page.getByRole("heading", { name: /wants to apply ConfigMap sandbox\/kg-console-e2e/ })).toBeVisible();
    await expect(page.getByText("approve-tainted-writes").first()).toBeVisible();
    await expect(page.getByText(/read untrusted text/)).toBeVisible(); // why it was held, in plain words
    await page.getByRole("button", { name: "Approve" }).click();
    await expect(page.getByText("approved", { exact: true })).toBeVisible();
    await expect(page.getByTestId("timeline")).toContainText("Approved by");

    // The agent retries the identical call: it runs, once.
    const ran = await agent.call("resources_create_or_update", args);
    expect(ran.isError, ran.text).toBe(false);
    await expect(live.locator('tr[data-outcome="forwarded"][data-rule="approve-tainted-writes+approval-used"]').first()).toBeVisible();
    // The same call again doesn't ride on that approval: the write changed the ConfigMap, so it
    // needs a new human decision (a fresh request), and it is not run.
    const again = await agent.call("resources_create_or_update", args);
    expect(again.text).toMatch(/^kubeguard: approval required: /);
    expect(again.text).not.toContain(id);
  } finally {
    await agent.close();
  }

  // The history shows the request as used, and the audit chain still verifies.
  await page.goto("/approvals");
  await expect(page.getByTestId("history").locator("tr").filter({ hasText: id.slice(0, 12) })).toContainText("used");
  await page.goto("/audit");
  await page.getByRole("link", { name: "Verify the chain" }).click();
  await expect(page.getByTestId("verify-result")).toContainText("Chain intact");
});

test("tool pins and the audit search work", async ({ page }) => {
  await signIn(page);
  await page.goto("/tools");
  await expect(page.getByTestId("no-quarantine")).toBeVisible();

  await page.goto("/audit?decision=deny");
  const rows = page.getByTestId("entries").locator("tbody tr");
  await expect(rows.first()).toBeVisible();
  for (const row of await rows.all()) await expect(row).toHaveAttribute("data-outcome", /denied|rejected|quarantined/);
});

test("rules: the policy in force, and a draft replayed against past calls", async ({ page }) => {
  // A read the draft below will match.
  const agent = await new McpSession(mcpUrl, agentKey).connect();
  try {
    expect((await agent.call("pods_list_in_namespace", { namespace: "sandbox" })).isError).toBe(false);
  } finally {
    await agent.close();
  }

  await signIn(page);
  await page.goto("/rules");
  await expect(page.getByTestId("policy")).toContainText("deny-secret-access");
  await expect(page.getByTestId("suggestions").or(page.getByTestId("no-suggestions"))).toBeVisible();

  const pg = page.getByTestId("playground");
  // A condition that doesn't compile is reported, not silently ignored.
  await pg.getByLabel("Rule name").fill("broken");
  await pg.locator("textarea[name=when]").fill("req.kind ==");
  await pg.getByRole("button", { name: "Replay against past calls" }).click();
  await expect(pg.getByRole("alert")).toBeVisible();

  // Refusing sandbox lists would have turned at least the read above from allowed to refused.
  await pg.getByLabel("Rule name").fill("deny-sandbox-lists");
  await pg.locator("textarea[name=when]").fill('req.verb == "list" && req.namespace == "sandbox"');
  await pg.getByRole("button", { name: "Replay against past calls" }).click();
  const bt = pg.getByTestId("backtest");
  await expect(bt).toBeVisible();
  expect(Number(await bt.getByTestId("changed").textContent())).toBeGreaterThan(0);
  await expect(bt).toContainText("allowed");
  await expect(bt).toContainText("refused");
});

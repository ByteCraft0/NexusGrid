import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const baseURL = process.env.NEXUS_GATEWAY_URL || 'http://127.0.0.1:8080';
const bootstrapToken = process.env.NEXUS_BOOTSTRAP_TOKEN;
const outRoot =
  process.env.NEXUS_NAV_REPORT_DIR ||
  'C:/Users/a2301/Documents/Projects/NexusGrid/Archive/Reports/Phase-07/Navigation-Continuity';

if (!bootstrapToken) {
  console.error('Missing NEXUS_BOOTSTRAP_TOKEN');
  process.exit(2);
}

const videoDir = path.join(outRoot, 'Videos');
fs.mkdirSync(videoDir, { recursive: true });

const consoleErrors = [];
const pageErrors = [];
const axeResults = {};

async function checkOverflow(page, label) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
  );
  if (overflow) {
    throw new Error(`Horizontal overflow detected at ${label}`);
  }
}

async function runAxe(page, label) {
  const results = await new AxeBuilder({ page }).analyze();
  const serious = results.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious');
  axeResults[label] = { total: results.violations.length, serious: serious.length };
  if (serious.length > 0) {
    console.error(`Axe violations on ${label}:`, JSON.stringify(serious, null, 2));
    throw new Error(`Serious/critical accessibility violations on ${label}: ${serious.length}`);
  }
}

async function setTheme(page, target) {
  const current = await page.evaluate(() => document.documentElement.getAttribute('data-theme'));
  if (current !== target) {
    const label = target === 'light' ? /Switch to light theme/i : /Switch to dark theme/i;
    await page.getByRole('button', { name: label }).click();
    await page.waitForTimeout(450);
  }
}

async function finalizeVideo(ctx, page, filename) {
  const video = page.video();
  await ctx.close();
  if (video) {
    const src = await video.path();
    const dest = path.join(videoDir, filename);
    if (fs.existsSync(dest)) fs.unlinkSync(dest);
    fs.renameSync(src, dest);
  }
}

const browser = await chromium.launch({ headless: true });
const authStatePath = path.join(outRoot, 'auth-state.json');

// 0. Authenticate once via BootstrapGate and save storageState (HttpOnly session cookie)
if (!fs.existsSync(authStatePath)) {
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByLabel(/One-Time Bootstrap Token/i).fill(bootstrapToken);
  await page.getByRole('button', { name: /Establish Session/i }).click();
  await page.getByRole('heading', { level: 1, name: /Cluster & Client Overview/i }).waitFor({ timeout: 15000 });
  await ctx.storageState({ path: authStatePath });
  await ctx.close();
}

// 1. 01-dashboard-page-transitions.webm: Jobs -> Workers -> Cluster -> Events -> Settings -> Overview (dark & light)
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  await setTheme(page, 'dark');
  await page.waitForTimeout(600);
  await runAxe(page, 'jobs-dark');

  const routeOrder = [
    { name: /^Workers/i, key: '/app/workers' },
    { name: /^Cluster/i, key: '/app/cluster' },
    { name: /^Events$/i, key: '/app/events' },
    { name: /^Settings$/i, key: '/app/settings' },
    { name: /^Overview$/i, key: '/app' },
  ];

  for (const r of routeOrder) {
    await page.getByRole('link', { name: r.name }).click();
    await page.locator(`[data-testid="route-transition-stage"][data-route-key="${r.key}"]`).waitFor({ timeout: 10000 });
    await page.waitForTimeout(650);
    await checkOverflow(page, `${r.key}-dark`);
  }

  // Switch to light theme and replay Jobs -> Workers -> Overview
  await setTheme(page, 'light');
  await page.getByRole('link', { name: /^Jobs$/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app/jobs"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);
  await runAxe(page, 'jobs-light');

  await page.getByRole('link', { name: /^Workers/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app/workers"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);

  await page.getByRole('link', { name: /^Overview$/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);

  await finalizeVideo(ctx, page, '01-dashboard-page-transitions.webm');
}

// 2. 02-navigation-loading-and-skeletons.webm: Controlled network delay to exercise genuine pending states & skeletons
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  // Delay workers & cluster API responses by 800ms to visibly verify topbar scanning + layout-aware skeletons
  await page.route('**/api/v1/workers*', async (route) => {
    await new Promise((r) => setTimeout(r, 800));
    await route.continue();
  });
  await page.route('**/api/v1/activity/*', async (route) => {
    await new Promise((r) => setTimeout(r, 800));
    await route.continue();
  });

  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  await setTheme(page, 'dark');
  await page.waitForTimeout(450);

  await page.getByRole('link', { name: /^Workers/i }).click();
  await page.locator('[data-testid="skeleton-workers"]').waitFor({ timeout: 5000 });
  await page.waitForTimeout(950);

  await page.getByRole('link', { name: /^Events$/i }).click();
  await page.locator('[data-testid="skeleton-events"]').waitFor({ timeout: 5000 });
  await page.waitForTimeout(950);

  await setTheme(page, 'light');
  await page.getByRole('link', { name: /^Cluster/i }).click();
  await page.waitForTimeout(1000);

  await finalizeVideo(ctx, page, '02-navigation-loading-and-skeletons.webm');
}

// 3. 03-home-and-dashboard-session-preservation.webm: Dashboard -> Home -> Launch Dashboard without re-auth
let homeRoundtripAuthRequests = 0;
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));
  page.on('request', (req) => {
    const u = req.url();
    if (u.includes('/api/auth/logout') || u.includes('/api/auth/bootstrap')) {
      homeRoundtripAuthRequests++;
    }
  });

  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await setTheme(page, 'dark');
  await page.waitForTimeout(500);

  // Verify Home link is above Overview in the sidebar
  const navLinks = page.locator('nav[aria-label="Dashboard navigation"] a');
  const firstHref = await navLinks.nth(0).getAttribute('href');
  if (firstHref !== '/') {
    throw new Error(`Expected first sidebar link to be '/', got ${firstHref}`);
  }

  await navLinks.nth(0).click();
  await page.getByRole('heading', { level: 1, name: /Compute beyond a single machine/i }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(700);

  // Return to dashboard via Launch Dashboard without signing out or bootstrapping
  await page.getByRole('link', { name: /Launch Dashboard/i }).first().click();
  await page.getByRole('heading', { level: 1, name: /Cluster & Client Overview/i }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);

  if (homeRoundtripAuthRequests !== 0) {
    throw new Error(`Expected 0 logout/bootstrap calls during Home roundtrip, saw ${homeRoundtripAuthRequests}`);
  }

  await finalizeVideo(ctx, page, '03-home-and-dashboard-session-preservation.webm');
}

// 4. 04-rapid-navigation-and-reduced-motion.webm: Rapid clicks, back/forward, and reduced-motion navigation
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(400);

  // Rapid repeated clicks
  await page.getByRole('link', { name: /^Workers/i }).click();
  await page.waitForTimeout(60);
  await page.getByRole('link', { name: /^Cluster/i }).click();
  await page.waitForTimeout(60);
  await page.getByRole('link', { name: /^Events$/i }).click();
  await page.waitForTimeout(60);
  await page.getByRole('link', { name: /^Overview$/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);

  // Browser back & forward
  await page.goBack();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app/events"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(400);
  await page.goForward();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(400);

  // Toggle Reduced Motion on in Settings and navigate immediately
  await page.getByRole('link', { name: /^Settings$/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app/settings"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(400);
  const rmSwitch = page.getByRole('switch', { name: /Reduced motion/i });
  if ((await rmSwitch.getAttribute('aria-checked')) !== 'true') {
    await rmSwitch.click();
    await page.waitForTimeout(300);
  }
  await page.getByRole('link', { name: /^Jobs$/i }).click();
  await page.locator('[data-testid="route-transition-stage"][data-route-key="/app/jobs"]').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);

  await finalizeVideo(ctx, page, '04-rapid-navigation-and-reduced-motion.webm');
}

await browser.close();

if (fs.existsSync(authStatePath)) fs.unlinkSync(authStatePath);

const summary = {
  baseURL,
  homeRoundtripAuthRequests,
  consoleErrorCount: consoleErrors.length,
  pageErrorCount: pageErrors.length,
  consoleErrors,
  pageErrors,
  axeResults,
  videos: fs.readdirSync(videoDir).sort(),
};

fs.writeFileSync(path.join(outRoot, 'verification-summary.json'), JSON.stringify(summary, null, 2));
console.log(JSON.stringify(summary, null, 2));

if (consoleErrors.length > 0 || pageErrors.length > 0) {
  process.exit(1);
}

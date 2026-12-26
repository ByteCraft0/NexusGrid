import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const baseURL = process.env.NEXUS_GATEWAY_URL;
const bootstrapToken = process.env.NEXUS_BOOTSTRAP_TOKEN;
const outDir = process.env.NEXUS_SCREENSHOT_DIR;
const recoveryJobId = process.env.NEXUS_RECOVERY_JOB_ID || '';

if (!baseURL || !bootstrapToken || !outDir) {
  console.error('Missing NEXUS_GATEWAY_URL, NEXUS_BOOTSTRAP_TOKEN, or NEXUS_SCREENSHOT_DIR');
  process.exit(2);
}

fs.mkdirSync(outDir, { recursive: true });

const consoleErrors = [];
const pageErrors = [];

const browser = await chromium.launch({ headless: true });
const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
const page = await context.newPage();

page.on('console', (msg) => {
  if (msg.type() === 'error') {
    consoleErrors.push(msg.text());
  }
});
page.on('pageerror', (err) => {
  pageErrors.push(err.message);
});

async function checkOverflow(label) {
  const overflow = await page.evaluate(() => {
    return document.documentElement.scrollWidth > document.documentElement.clientWidth + 1;
  });
  if (overflow) {
    throw new Error(`Horizontal overflow detected at ${label}`);
  }
}

async function checkSidebarOffCanvas(label) {
  const rect = await page.evaluate(() => {
    const sb = document.querySelector('.dash-sidebar');
    const main = document.querySelector('main.dash-content');
    if (!sb || !main) return null;
    const sbR = sb.getBoundingClientRect();
    const mainR = main.getBoundingClientRect();
    const style = window.getComputedStyle(sb);
    return { sbRight: sbR.right, mainLeft: mainR.left, visibility: style.visibility };
  });
  if (!rect || (rect.sbRight > 1 && rect.visibility !== 'hidden') || rect.mainLeft < 0) {
    throw new Error(`Sidebar overlaps or clips content at ${label}: ${JSON.stringify(rect)}`);
  }
}

async function settle(ms = 450) {
  await page.waitForTimeout(ms);
}
async function runAxe(label) {
  const results = await new AxeBuilder({ page }).analyze();
  const serious = results.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious');
  if (serious.length > 0) {
    console.error(`Axe violations on ${label}:`, JSON.stringify(serious, null, 2));
    throw new Error(`Serious/critical accessibility violations on ${label}: ${serious.length}`);
  }
  return results.violations.length;
}

// 1. Landing Page at 1440px (dark) + Axe + interactive motion checks
await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
await settle(500);
await checkOverflow('landing-1440-dark');
const landingAxe = await runAxe('landing-1440-dark');
await page.screenshot({ path: path.join(outDir, 'landing-1440-dark.png'), fullPage: false });

// Verify interactive landing-page controls (architecture layer switch, code tab switch)
await page.getByText('PostgreSQL Persistence').click();
await page.getByRole('heading', { name: /ACID State & Result Aggregation/i }).waitFor({ timeout: 5000 });
await page.getByRole('button', { name: 'Python SDK' }).click();
await page.getByText(/submit_count_primes/i).waitFor({ timeout: 5000 });
await page.getByRole('button', { name: 'Go CLI' }).click();

// Toggle to light theme and capture landing at 390px
await page.getByRole('button', { name: /Switch to light theme/i }).click();
await page.setViewportSize({ width: 390, height: 844 });
await page.waitForTimeout(250);
await checkOverflow('landing-390-light');
await page.screenshot({ path: path.join(outDir, 'landing-390-light.png'), fullPage: false });

// Restore dark theme and 1440px for dashboard
await page.getByRole('button', { name: /Switch to dark theme/i }).click();
await page.setViewportSize({ width: 1440, height: 900 });

// 2. Navigate to /app and bootstrap session
await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
await page.getByLabel('One-Time Bootstrap Token').fill(bootstrapToken);
await page.getByRole('button', { name: /Establish Session/i }).click();
await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
await settle(500);
await checkOverflow('overview-1440-dark');
const overviewAxe = await runAxe('overview-1440-dark');
await page.screenshot({ path: path.join(outDir, 'overview-1440-dark.png') });

// 3. Submit count_primes_v1 (1..100000, chunk 25000) via browser
await page.getByRole('link', { name: 'Jobs', exact: true }).click();
await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
await page.getByRole('main').getByRole('button', { name: /Submit Job/i }).click();

// Wait for 9,592 primes to appear in the quick inspection panel or job details
await page.getByText('9,592 primes').first().waitFor({ timeout: 20000 });
await page.screenshot({ path: path.join(outDir, 'jobs-1440-dark.png') });

// Open Full Execution Explorer
await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
await page.getByText('9,592 primes').first().waitFor({ timeout: 10000 });
const jobId = (await page.locator('h1').first().textContent())?.trim() || '';
await page.screenshot({ path: path.join(outDir, 'job-details-1440-dark.png') });

// Open Task Inspection Drawer
await page.locator('tbody tr').first().click();
await page.getByText('TASK INSPECTION DRAWER').waitFor({ timeout: 5000 });
await page.getByRole('button', { name: 'Close drawer' }).click();

// 4. Workers, Cluster Topology, Events, Settings
const dashNav = page.getByRole('navigation', { name: 'Dashboard navigation' });
await dashNav.getByRole('link', { name: /Workers/i }).click();
await page.getByText('OPERATOR READ-ONLY').waitFor({ timeout: 10000 });
await page.getByText('w1').first().waitFor({ timeout: 10000 });
await page.screenshot({ path: path.join(outDir, 'workers-1440-dark.png') });

await dashNav.getByRole('link', { name: /Cluster/i }).click();
await page.getByText('LIVE TOPOLOGY').waitFor({ timeout: 10000 });
await page.locator('svg text', { hasText: 'w1' }).first().waitFor({ timeout: 10000 });
await settle(300);

// Verify only Cluster nav item is active
const activeNavs = await dashNav.locator('.dash-nav-item.active').allTextContents();
if (activeNavs.length !== 1 || !activeNavs[0].includes('Cluster')) {
  throw new Error(`Expected only Cluster nav active, got: ${JSON.stringify(activeNavs)}`);
}

// Verify topology interactive controls: zoom, fit, filter, node selection, accessible list view
await page.getByRole('button', { name: 'Zoom in' }).click();
await page.getByRole('button', { name: 'Zoom out' }).click();
await page.getByRole('button', { name: /Fit/i }).click();
await page.getByRole('button', { name: 'ACTIVE', exact: true }).click();
await page.getByRole('button', { name: 'ALL', exact: true }).click();
await page.getByRole('button', { name: /Accessible List View/i }).click();
await page.getByRole('button', { name: /Graph View/i }).click();
await settle(300);
await page.screenshot({ path: path.join(outDir, 'topology-1440-dark.png') });

await dashNav.getByRole('link', { name: /Events/i }).click();
await page.getByText('AUTHORITATIVE').first().waitFor({ timeout: 10000 });
const eventsAxe = await runAxe('events-1440-dark');
await page.screenshot({ path: path.join(outDir, 'events-1440-dark.png') });

await dashNav.getByRole('link', { name: /Settings/i }).click();
await page.getByText('Controller & Identity').waitFor({ timeout: 10000 });
await settle(300);
const settingsAxe = await runAxe('settings-1440-dark');
await page.screenshot({ path: path.join(outDir, 'settings-1440-dark.png') });

if (recoveryJobId) {
  await page.goto(`${baseURL}/app/jobs/${encodeURIComponent(recoveryJobId)}`, { waitUntil: 'networkidle' });
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await settle(450);
  await page.screenshot({ path: path.join(outDir, 'job-details-recovery-1440-dark.png') });
}

// 5. Responsive checks at 1280px, 768px, 390px + Light theme on Overview
await dashNav.getByRole('link', { name: 'Overview', exact: true }).click();
await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
await settle(500);

await page.setViewportSize({ width: 1280, height: 800 });
await settle(450);
await checkOverflow('overview-1280-dark');
await page.screenshot({ path: path.join(outDir, 'overview-1280-dark.png') });

await page.setViewportSize({ width: 768, height: 1024 });
await settle(450);
await checkOverflow('overview-768-dark');
await checkSidebarOffCanvas('overview-768-dark');
// Test interactive tablet drawer open + Escape dismiss
await page.getByRole('button', { name: /Open navigation menu/i }).click();
await settle(250);
await page.keyboard.press('Escape');
await settle(250);
await checkSidebarOffCanvas('overview-768-dark-after-escape');
await page.screenshot({ path: path.join(outDir, 'overview-768-dark.png') });

await page.setViewportSize({ width: 390, height: 844 });
await settle(450);
await checkOverflow('overview-390-dark');
await checkSidebarOffCanvas('overview-390-dark');
await page.screenshot({ path: path.join(outDir, 'overview-390-dark.png') });

// Light theme at 1440px
await page.setViewportSize({ width: 1440, height: 900 });
await page.getByRole('button', { name: /Switch to light theme/i }).click();
await settle(500);
await page.screenshot({ path: path.join(outDir, 'overview-1440-light.png') });

await browser.close();

if (consoleErrors.length > 0 || pageErrors.length > 0) {
  console.error('Console/Page errors:', { consoleErrors, pageErrors });
  process.exit(1);
}

console.log(JSON.stringify({
  ok: true,
  browserJobId: jobId,
  landingAxeViolations: landingAxe,
  overviewAxeViolations: overviewAxe,
  eventsAxeViolations: eventsAxe,
  settingsAxeViolations: settingsAxe,
  consoleErrors: consoleErrors.length,
  pageErrors: pageErrors.length,
}));

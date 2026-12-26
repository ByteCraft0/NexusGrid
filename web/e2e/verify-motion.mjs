import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const baseURL = process.env.NEXUS_GATEWAY_URL;
const bootstrapToken = process.env.NEXUS_BOOTSTRAP_TOKEN;
const motionDir = process.env.NEXUS_MOTION_DIR;
const screenshotDir = process.env.NEXUS_SCREENSHOT_DIR;

if (!baseURL || !bootstrapToken || !motionDir || !screenshotDir) {
  console.error('Missing NEXUS_GATEWAY_URL, NEXUS_BOOTSTRAP_TOKEN, NEXUS_MOTION_DIR, or NEXUS_SCREENSHOT_DIR');
  process.exit(2);
}

fs.mkdirSync(motionDir, { recursive: true });
fs.mkdirSync(screenshotDir, { recursive: true });

const consoleErrors = [];
const pageErrors = [];

const browser = await chromium.launch({ headless: true });

async function newRecordedContext(viewport, videoName) {
  const ctx = await browser.newContext({
    viewport,
    recordVideo: { dir: motionDir, size: viewport },
  });
  const page = await ctx.newPage();
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));
  return { ctx, page, videoName };
}

async function finalizeVideo(ctx, page, videoName) {
  const video = page.video();
  await ctx.close();
  if (video) {
    const src = await video.path();
    const dest = path.join(motionDir, videoName);
    if (fs.existsSync(dest)) fs.unlinkSync(dest);
    fs.renameSync(src, dest);
  }
}

async function checkOverflow(page, label) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth + 1,
  );
  if (overflow) throw new Error(`Horizontal overflow detected at ${label}`);
}

async function checkAxe(page, label) {
  const results = await new AxeBuilder({ page }).analyze();
  const serious = results.violations.filter((v) => v.impact === 'critical' || v.impact === 'serious');
  if (serious.length > 0) {
    throw new Error(`Serious/critical accessibility violations on ${label}: ${JSON.stringify(serious)}`);
  }
}

// 1. Landing Page Motion Recording (1440x900)
{
  const { ctx, page, videoName } = await newRecordedContext(
    { width: 1440, height: 900 },
    '01-landing-motion.webm',
  );
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
  await page.waitForTimeout(550);
  await page.screenshot({ path: path.join(motionDir, '01-hero-entry.png') });

  // Scroll through takeover, animated boundary, typography zoom
  await page.evaluate(() => window.scrollTo({ top: 520, behavior: 'smooth' }));
  await page.waitForTimeout(600);
  await page.screenshot({ path: path.join(motionDir, '02-takeover-and-boundary.png') });

  await page.evaluate(() => window.scrollTo({ top: 1050, behavior: 'smooth' }));
  await page.waitForTimeout(600);
  await page.screenshot({ path: path.join(motionDir, '03-typography-zoom.png') });

  // Scroll to Carousel Depth & interact
  await page.getByLabel('Core capabilities carousel').scrollIntoViewIfNeeded();
  await page.waitForTimeout(450);
  await page.screenshot({ path: path.join(motionDir, '04-carousel-center.png') });
  await page.getByRole('button', { name: /Next capability/i }).click();
  await page.waitForTimeout(350);
  await page.screenshot({ path: path.join(motionDir, '05-carousel-next.png') });
  await page.getByRole('button', { name: /Previous capability/i }).click();
  await page.waitForTimeout(350);

  // Scroll past demo for push-back transition
  await page.getByText(/04 · FAULT TOLERANCE/i).scrollIntoViewIfNeeded();
  await page.waitForTimeout(550);
  await page.screenshot({ path: path.join(motionDir, '06-pushback-transition.png') });

  // Theme wipe dark -> light -> dark
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }));
  await page.waitForTimeout(200);
  await page.getByRole('button', { name: /Switch to light theme/i }).click();
  await page.waitForTimeout(420);
  await page.screenshot({ path: path.join(motionDir, '07-theme-wipe-light.png') });
  await page.getByRole('button', { name: /Switch to dark theme/i }).click();
  await page.waitForTimeout(420);

  await checkOverflow(page, 'landing-motion-1440');
  await checkAxe(page, 'landing-motion-1440');
  await finalizeVideo(ctx, page, videoName);
}

// 2. Dashboard Motion Recording (1440x900): Worker Fan-Out, Drag-Lift, Toast Stack, Shared-Element
let authStorageState;
{
  const { ctx, page, videoName } = await newRecordedContext(
    { width: 1440, height: 900 },
    '02-dashboard-motion.webm',
  );
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByLabel('One-Time Bootstrap Token').fill(bootstrapToken);
  await page.getByRole('button', { name: /Establish Session/i }).click();
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  authStorageState = await ctx.storageState();
  await page.waitForTimeout(400);

  // Operational Worker Fan-Out on Overview
  const fanOutBtn = page.getByRole('button', { name: /Fan out/i });
  await fanOutBtn.waitFor({ timeout: 10000 });
  await page.screenshot({ path: path.join(motionDir, '08-worker-fanout-collapsed.png') });
  await fanOutBtn.click();
  await page.waitForTimeout(450);
  await page.screenshot({ path: path.join(motionDir, '09-worker-fanout-expanded.png') });

  // Topology Drag-Lift & Reset Layout
  const dashNav = page.getByRole('navigation', { name: 'Dashboard navigation' });
  await dashNav.getByRole('link', { name: /Cluster/i }).click();
  await page.getByText('LIVE TOPOLOGY').waitFor({ timeout: 10000 });
  const workerNode = page.locator('[data-topology-worker]').first();
  await workerNode.waitFor({ timeout: 10000 });
  const box = await workerNode.boundingBox();
  if (!box) throw new Error('Worker node bounding box missing');
  await page.screenshot({ path: path.join(motionDir, '10-topology-before-drag.png') });
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + 70, box.y + box.height / 2 - 45, { steps: 10 });
  await page.waitForTimeout(150);
  const draggingAttr = await workerNode.getAttribute('data-dragging');
  if (draggingAttr !== 'true') throw new Error('Expected data-dragging="true" during topology drag');
  await page.screenshot({ path: path.join(motionDir, '11-topology-during-drag-lift.png') });
  await page.mouse.up();
  await page.waitForTimeout(200);
  await page.getByRole('button', { name: /Reset Layout/i }).click();
  await page.waitForTimeout(250);

  // Jobs: Submit + Toast + Shared-element transition to Execution Explorer
  await dashNav.getByRole('link', { name: 'Jobs', exact: true }).click();
  await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
  await page.getByRole('main').getByRole('button', { name: /Submit Job/i }).click();
  await page.getByText('Job submitted').waitFor({ timeout: 10000 });
  await page.screenshot({ path: path.join(motionDir, '12-toast-stack.png') });
  await page.getByText('9,592 primes').first().waitFor({ timeout: 20000 });
  await page.waitForTimeout(300);

  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await page.waitForTimeout(400);
  await page.screenshot({ path: path.join(motionDir, '13-shared-element-job-details.png') });
  await page.getByRole('button', { name: /Back to Jobs/i }).click();
  await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(350);

  await checkAxe(page, 'jobs-motion-1440');
  await finalizeVideo(ctx, page, videoName);
}

// 3. Mobile Swipe Actions at 390px and 768px
for (const [label, viewport, videoName] of [
  ['390px', { width: 390, height: 844 }, '03-mobile-swipe-390.webm'],
  ['768px', { width: 768, height: 1024 }, '04-mobile-swipe-768.webm'],
]) {
  const ctx = await browser.newContext({
    viewport,
    storageState: authStorageState,
    recordVideo: { dir: motionDir, size: viewport },
  });
  const page = await ctx.newPage();
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  const swipeRow = page.locator('[data-swipe-job-row]').first();
  await swipeRow.waitFor({ timeout: 10000 });
  const box = await swipeRow.boundingBox();
  if (!box) throw new Error(`Swipe row missing at ${label}`);

  await page.mouse.move(box.x + box.width - 30, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + 40, box.y + box.height / 2, { steps: 10 });
  await page.mouse.up();
  await page.waitForTimeout(300);

  const isOpen = await swipeRow.getAttribute('data-swipe-open');
  if (isOpen !== 'true') throw new Error(`Expected swipe row open at ${label}`);
  await page.screenshot({ path: path.join(motionDir, `14-mobile-swipe-${label}.png`) });

  await swipeRow.getByRole('button', { name: /Dismiss actions/i }).click();
  await page.waitForTimeout(250);
  await checkOverflow(page, `jobs-mobile-${label}`);
  await checkAxe(page, `jobs-mobile-${label}`);
  await finalizeVideo(ctx, page, videoName);
}

await browser.close();

if (consoleErrors.length > 0 || pageErrors.length > 0) {
  console.error('Console/Page errors:', { consoleErrors, pageErrors });
  process.exit(1);
}

console.log(JSON.stringify({ ok: true, motionDir, screenshotDir, consoleErrors: 0, pageErrors: 0 }));

import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const baseURL = process.env.NEXUS_GATEWAY_URL;
const bootstrapToken = process.env.NEXUS_BOOTSTRAP_TOKEN;
const motionDir = process.env.NEXUS_MOTION_DIR;

if (!baseURL || !bootstrapToken || !motionDir) {
  console.error('Missing NEXUS_GATEWAY_URL, NEXUS_BOOTSTRAP_TOKEN, or NEXUS_MOTION_DIR');
  process.exit(2);
}

fs.mkdirSync(motionDir, { recursive: true });

const consoleErrors = [];
const pageErrors = [];
const browser = await chromium.launch({ headless: true });

async function newRecordedContext(viewport, options = {}) {
  const ctx = await browser.newContext({
    viewport,
    recordVideo: { dir: motionDir, size: viewport },
    ...options,
  });
  const page = await ctx.newPage();
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));
  return { ctx, page };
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

// 1. 01-landing-entry.webm (5-step hero choreography + Text Decode + Checkmark Draw + Replay Simulation)
{
  const { ctx, page } = await newRecordedContext({ width: 1440, height: 900 });
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
  await page.waitForTimeout(1400);

  // Demonstrate Replay Simulation in count_primes_v1 demo
  const replayBtn = page.getByRole('button', { name: /Replay Simulation/i });
  await replayBtn.scrollIntoViewIfNeeded();
  await page.waitForTimeout(600);
  await replayBtn.click();
  await page.waitForTimeout(1800);

  // Demonstrate AnimatedCheckmark on Copy Quick-Start
  const copyBtn = page.getByRole('button', { name: /^Copy$/i });
  await copyBtn.scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
  await copyBtn.click();
  await page.waitForTimeout(1100);

  await checkOverflow(page, '01-landing-entry');
  await checkAxe(page, '01-landing-entry');
  await finalizeVideo(ctx, page, '01-landing-entry.webm');
}

// 2. 02-section-transitions.webm (All 7 landing section transitions, paced)
{
  const { ctx, page } = await newRecordedContext({ width: 1440, height: 900 });
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
  await page.waitForTimeout(900);

  // Seamless blend + Animated boundary edge
  await page.evaluate(() => window.scrollTo({ top: 520, behavior: 'smooth' }));
  await page.waitForTimeout(1300);

  // Fullscreen takeover + Typography zoom on 02 · System Architecture
  await page.locator('#architecture').scrollIntoViewIfNeeded();
  await page.waitForTimeout(1300);

  // Shared-element indicator between Architecture layers + Expanding Panel
  await page.getByText('Controller Authority').click();
  await page.waitForTimeout(700);
  await page.getByText('PostgreSQL Persistence').click();
  await page.waitForTimeout(700);
  await page.getByRole('button', { name: /Expand Layer Internals/i }).click();
  await page.waitForTimeout(1000);
  await page.getByRole('button', { name: /Collapse Layer Internals/i }).click();
  await page.waitForTimeout(800);

  // Carousel depth
  await page.getByLabel('Core capabilities carousel').scrollIntoViewIfNeeded();
  await page.waitForTimeout(900);
  await page.getByRole('button', { name: /Next capability/i }).click();
  await page.waitForTimeout(800);
  await page.getByRole('button', { name: /Previous capability/i }).click();
  await page.waitForTimeout(800);

  // Push-back effect: Demo section receding as 04 · Fault Tolerance rises
  await page.getByText(/Watch count_primes_v1/i).scrollIntoViewIfNeeded();
  await page.waitForTimeout(900);
  await page.getByText(/04 · FAULT TOLERANCE/i).scrollIntoViewIfNeeded();
  await page.waitForTimeout(1200);

  // Shared-element tab indicator in 05 · Developer Experience
  await page.getByRole('button', { name: 'Python SDK' }).scrollIntoViewIfNeeded();
  await page.waitForTimeout(600);
  await page.getByRole('button', { name: 'Python SDK' }).click();
  await page.waitForTimeout(700);
  await page.getByRole('button', { name: 'gRPC Proto' }).click();
  await page.waitForTimeout(700);

  await checkOverflow(page, '02-section-transitions');
  await finalizeVideo(ctx, page, '02-section-transitions.webm');
}

// 3. 03-theme-wipe.webm (Radial theme wipe dark -> light -> dark)
{
  const { ctx, page } = await newRecordedContext({ width: 1440, height: 900 });
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
  await page.waitForTimeout(800);

  await page.getByRole('button', { name: /Switch to light theme/i }).click();
  await page.waitForTimeout(1100);
  await page.getByRole('button', { name: /Switch to dark theme/i }).click();
  await page.waitForTimeout(1100);

  await checkAxe(page, '03-theme-wipe');
  await finalizeVideo(ctx, page, '03-theme-wipe.webm');
}

// Authenticate once and reuse storageState for dashboard recordings
let authStorageState;
{
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await ctx.newPage();
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByLabel('One-Time Bootstrap Token').fill(bootstrapToken);
  await page.getByRole('button', { name: /Establish Session/i }).click();
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  authStorageState = await ctx.storageState();
  await ctx.close();
}

// 4. 04-dashboard-interactions.webm (Odometer, Worker Fan-Out + Collapse, Drag Lift, Toast Stack)
{
  const { ctx, page } = await newRecordedContext({ width: 1440, height: 900 }, { storageState: authStorageState });
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(900);

  // Worker Fan-Out expand & collapse
  const fanOutBtn = page.getByRole('button', { name: /Fan out/i });
  await fanOutBtn.waitFor({ timeout: 10000 });
  await fanOutBtn.click();
  await page.waitForTimeout(1100);
  await page.getByRole('button', { name: /workers.*Collapse/i }).click();
  await page.waitForTimeout(900);

  // Cluster Topology Drag-Lift & Reset Layout
  const dashNav = page.getByRole('navigation', { name: 'Dashboard navigation' });
  await dashNav.getByRole('link', { name: /Cluster/i }).click();
  await page.getByText('LIVE TOPOLOGY').waitFor({ timeout: 10000 });
  const workerNode = page.locator('[data-topology-worker]').first();
  await workerNode.waitFor({ timeout: 10000 });
  const box = await workerNode.boundingBox();
  if (!box) throw new Error('Worker node bounding box missing');
  await page.waitForTimeout(600);
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + box.width / 2 + 80, box.y + box.height / 2 - 45, { steps: 14 });
  await page.waitForTimeout(500);
  if ((await workerNode.getAttribute('data-dragging')) !== 'true') {
    throw new Error('Expected data-dragging="true" during topology drag');
  }
  await page.mouse.up();
  await page.waitForTimeout(700);
  await page.getByRole('button', { name: /Reset Layout/i }).click();
  await page.waitForTimeout(800);

  // Jobs: Submit two quick jobs to show Toast Stacking + Collapse dismiss
  await dashNav.getByRole('link', { name: 'Jobs', exact: true }).click();
  await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);
  const submitBtn = page.getByRole('main').getByRole('button', { name: /Submit Job/i });
  await submitBtn.click();
  await page.getByText('Job submitted').first().waitFor({ timeout: 10000 });
  await page.waitForTimeout(300);
  await submitBtn.click();
  await page.waitForTimeout(1000);
  // Dismiss top toast to demonstrate collapse animation
  const dismissToast = page.getByRole('button', { name: /Dismiss notification/i }).first();
  if (await dismissToast.isVisible()) {
    await dismissToast.click();
  }
  await page.waitForTimeout(900);

  // Navigate back to Overview to observe updated Odometer count
  await dashNav.getByRole('link', { name: 'Overview', exact: true }).click();
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(1100);

  await checkAxe(page, '04-dashboard-interactions');
  await finalizeVideo(ctx, page, '04-dashboard-interactions.webm');
}

// 5. 05-shared-element-navigation.webm (Forward & Backward, verifying zero stretched text / overlap)
{
  const { ctx, page } = await newRecordedContext({ width: 1440, height: 900 }, { storageState: authStorageState });
  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(900);

  // Forward navigation
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await page.waitForTimeout(1100);

  // Verify h1 typography proportions (no transform scale distortion)
  const h1Transform = await page.locator('h1').first().evaluate((el) => window.getComputedStyle(el).transform);
  if (h1Transform !== 'none') {
    throw new Error(`Unexpected transform on JobDetailsPage h1: ${h1Transform}`);
  }

  // Backward navigation
  await page.getByRole('button', { name: /Back to Jobs/i }).click();
  await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(1100);

  const h2Transform = await page.locator('h2').last().evaluate((el) => window.getComputedStyle(el).transform);
  if (h2Transform !== 'none') {
    throw new Error(`Unexpected transform on JobsPage h2 after return: ${h2Transform}`);
  }

  await checkAxe(page, '05-shared-element-navigation');
  await finalizeVideo(ctx, page, '05-shared-element-navigation.webm');
}

// 6 & 7. 06-mobile-swipe-390.webm and 07-tablet-swipe-768.webm
for (const [label, viewport, videoName] of [
  ['390px', { width: 390, height: 844 }, '06-mobile-swipe-390.webm'],
  ['768px', { width: 768, height: 1024 }, '07-tablet-swipe-768.webm'],
]) {
  const { ctx, page } = await newRecordedContext(viewport, { storageState: authStorageState });
  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  const swipeRow = page.locator('[data-swipe-job-row]').first();
  await swipeRow.waitFor({ timeout: 10000 });
  await page.waitForTimeout(700);

  const box = await swipeRow.boundingBox();
  if (!box) throw new Error(`Swipe row missing at ${label}`);

  // Horizontal swipe right-to-left
  await page.mouse.move(box.x + box.width - 24, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x + 36, box.y + box.height / 2, { steps: 14 });
  await page.waitForTimeout(350);

  // Assert zero native text selection during drag
  const selectedDuringDrag = await page.evaluate(() => window.getSelection()?.toString() || '');
  if (selectedDuringDrag.length > 0) {
    throw new Error(`Unintended text selection during swipe at ${label}: "${selectedDuringDrag}"`);
  }

  await page.mouse.up();
  await page.waitForTimeout(800);

  const isOpen = await swipeRow.getAttribute('data-swipe-open');
  if (isOpen !== 'true') throw new Error(`Expected swipe row open at ${label}`);

  // Dismiss via accessible button
  await swipeRow.getByRole('button', { name: /Dismiss actions/i }).click();
  await page.waitForTimeout(700);

  // Verify vertical scroll still functions
  await page.evaluate(() => window.scrollTo({ top: 180, behavior: 'smooth' }));
  await page.waitForTimeout(600);

  await checkOverflow(page, `jobs-mobile-${label}`);
  await checkAxe(page, `jobs-mobile-${label}`);
  await finalizeVideo(ctx, page, videoName);
}

// 8. 08-reduced-motion.webm (prefers-reduced-motion: reduce)
{
  const { ctx, page } = await newRecordedContext(
    { width: 1440, height: 900 },
    { storageState: authStorageState, reducedMotion: 'reduce' },
  );
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByText('Compute beyond a single machine.').waitFor({ timeout: 10000 });
  await page.waitForTimeout(800);

  // Instant theme swap
  await page.getByRole('button', { name: /Switch to light theme/i }).click();
  await page.waitForTimeout(600);
  await page.getByRole('button', { name: /Switch to dark theme/i }).click();
  await page.waitForTimeout(600);

  // Dashboard instant fan-out & direct route navigation
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);
  await page.getByRole('button', { name: /Fan out/i }).click();
  await page.waitForTimeout(700);

  await page.goto(`${baseURL}/app/jobs`, { waitUntil: 'networkidle' });
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await page.waitForTimeout(800);

  await checkAxe(page, '08-reduced-motion');
  await finalizeVideo(ctx, page, '08-reduced-motion.webm');
}

await browser.close();

if (consoleErrors.length > 0 || pageErrors.length > 0) {
  console.error('Console/Page errors:', { consoleErrors, pageErrors });
  process.exit(1);
}

console.log(JSON.stringify({ ok: true, motionDir, videos: 8, consoleErrors: 0, pageErrors: 0 }));

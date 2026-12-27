import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';
import fs from 'node:fs';
import path from 'node:path';

const baseURL = process.env.NEXUS_GATEWAY_URL || 'http://127.0.0.1:8080';
const bootstrapToken = process.env.NEXUS_BOOTSTRAP_TOKEN;
const outRoot = process.env.NEXUS_FINAL_UI_DIR;

if (!bootstrapToken || !outRoot) {
  console.error('Missing NEXUS_BOOTSTRAP_TOKEN or NEXUS_FINAL_UI_DIR');
  process.exit(2);
}

const afterDir = path.join(outRoot, 'After');
const videoDir = path.join(outRoot, 'Videos');
fs.mkdirSync(afterDir, { recursive: true });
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

// 1. Capture exceptional unauthenticated states (BootstrapGate light) + Landing Page screenshots + Authenticate once
const authStatePath = path.join(outRoot, 'auth-state.json');
{
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 } });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  // Landing Page (1440 dark & light, 1920 dark, 390 light)
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByRole('heading', { level: 1 }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(700);
  await checkOverflow(page, 'landing-1440-dark');
  await runAxe(page, 'landing-1440-dark');
  await page.screenshot({ path: path.join(afterDir, 'landing-1440-dark.png') });

  await setTheme(page, 'light');
  await checkOverflow(page, 'landing-1440-light');
  await runAxe(page, 'landing-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'landing-1440-light.png') });

  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(300);
  await checkOverflow(page, 'landing-390-light');
  await page.screenshot({ path: path.join(afterDir, 'landing-390-light.png') });

  await setTheme(page, 'dark');
  await page.setViewportSize({ width: 1920, height: 1080 });
  await page.waitForTimeout(300);
  await checkOverflow(page, 'landing-1920-dark');
  await page.screenshot({ path: path.join(afterDir, 'landing-1920-dark.png') });

  // Exceptional state: 404 NotFoundPage (light)
  await page.setViewportSize({ width: 1440, height: 900 });
  await setTheme(page, 'light');
  await page.goto(`${baseURL}/nonexistent-route`, { waitUntil: 'networkidle' });
  await page.waitForTimeout(350);
  await page.screenshot({ path: path.join(afterDir, 'not-found-1440-light.png') });

  // Exceptional state: BootstrapGate (light) before authenticating
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByLabel('One-Time Bootstrap Token').waitFor({ timeout: 10000 });
  await page.waitForTimeout(350);
  await page.screenshot({ path: path.join(afterDir, 'bootstrap-gate-1440-light.png') });

  // Authenticate once and save storageState
  await page.getByLabel('One-Time Bootstrap Token').fill(bootstrapToken);
  await page.getByRole('button', { name: /Establish Session/i }).click();
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await ctx.storageState({ path: authStatePath });
  await ctx.close();
}

// 2. Capture all authenticated dashboard AFTER screenshots (both themes + responsive viewports)
{
  const ctx = await browser.newContext({ viewport: { width: 1440, height: 900 }, storageState: authStatePath });
  const page = await ctx.newPage();
  page.on('console', (m) => { if (m.type() === 'error') consoleErrors.push(m.text()); });
  page.on('pageerror', (e) => pageErrors.push(e.message));

  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(500);

  // Overview (dark & light + 1280, 1024, 768, 390)
  await setTheme(page, 'dark');
  await checkOverflow(page, 'overview-1440-dark');
  await runAxe(page, 'overview-1440-dark');
  await page.screenshot({ path: path.join(afterDir, 'overview-1440-dark.png') });

  await setTheme(page, 'light');
  await checkOverflow(page, 'overview-1440-light');
  await runAxe(page, 'overview-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'overview-1440-light.png') });

  for (const [w, h, label] of [
    [1280, 800, 'overview-1280-dark'],
    [1024, 768, 'overview-1024-light'],
    [768, 1024, 'overview-768-light'],
    [390, 844, 'overview-390-light'],
  ]) {
    await setTheme(page, label.includes('dark') ? 'dark' : 'light');
    await page.setViewportSize({ width: w, height: h });
    await page.waitForTimeout(300);
    await checkOverflow(page, label);
    await page.screenshot({ path: path.join(afterDir, `${label}.png`) });
  }

  await page.setViewportSize({ width: 1440, height: 900 });
  const dashNav = page.getByRole('navigation', { name: 'Dashboard navigation' });

  // Jobs (submit a real count_primes_v1 job and capture both themes)
  await dashNav.getByRole('link', { name: /Jobs/i }).click();
  await page.getByRole('heading', { name: 'Submit Workload' }).waitFor({ timeout: 10000 });
  await page.getByRole('main').getByRole('button', { name: /Submit Job/i }).click();
  await page.getByText('9,592 primes').first().waitFor({ timeout: 25000 });
  await setTheme(page, 'dark');
  await page.waitForTimeout(400);
  await page.screenshot({ path: path.join(afterDir, 'jobs-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'jobs-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'jobs-1440-light.png') });

  // Job Details (both themes)
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);
  await setTheme(page, 'dark');
  await page.screenshot({ path: path.join(afterDir, 'job-details-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'job-details-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'job-details-1440-light.png') });

  // Workers (both themes)
  await dashNav.getByRole('link', { name: /Workers/i }).click();
  await page.getByText('OPERATOR READ-ONLY').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);
  await setTheme(page, 'dark');
  await page.screenshot({ path: path.join(afterDir, 'workers-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'workers-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'workers-1440-light.png') });

  // Cluster Topology (both themes)
  await dashNav.getByRole('link', { name: /Cluster/i }).click();
  await page.getByText('LIVE TOPOLOGY').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);
  await setTheme(page, 'dark');
  await page.screenshot({ path: path.join(afterDir, 'topology-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'topology-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'topology-1440-light.png') });

  // Events (both themes + expand detail)
  await dashNav.getByRole('link', { name: /Events/i }).click();
  await page.getByText('AUTHORITATIVE').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);
  const expandBtn = page.getByRole('button', { name: /Expand event details/i }).first();
  if (await expandBtn.count()) {
    await expandBtn.click();
    await page.waitForTimeout(300);
  }
  await setTheme(page, 'dark');
  await page.screenshot({ path: path.join(afterDir, 'events-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'events-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'events-1440-light.png') });

  // Settings (both themes)
  await dashNav.getByRole('link', { name: /Settings/i }).click();
  await page.getByText('Controller & Identity').waitFor({ timeout: 10000 });
  await page.waitForTimeout(450);
  await setTheme(page, 'dark');
  await page.screenshot({ path: path.join(afterDir, 'settings-1440-dark.png') });
  await setTheme(page, 'light');
  await runAxe(page, 'settings-1440-light');
  await page.screenshot({ path: path.join(afterDir, 'settings-1440-light.png') });

  await ctx.close();
}

// 3. Video 1: Landing Hero + Vanta + Lenis + 7 Section Transitions + Theme Wipe (paced)
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  await page.goto(`${baseURL}/`, { waitUntil: 'networkidle' });
  await page.getByRole('heading', { level: 1 }).waitFor({ timeout: 10000 });
  await page.waitForTimeout(1200);

  // Move mouse gently across hero for Vanta + SpotlightCard
  await page.mouse.move(400, 320, { steps: 15 });
  await page.mouse.move(950, 360, { steps: 20 });
  await page.waitForTimeout(700);

  // Paced smooth scroll through all 7 section transitions
  for (const y of [600, 1200, 1850, 2450, 3100, 3750]) {
    await page.evaluate((pos) => window.scrollTo({ top: pos, behavior: 'smooth' }), y);
    await page.waitForTimeout(950);
  }

  // Replay simulation & copy checkmark
  const replayBtn = page.getByRole('button', { name: /Replay Simulation/i });
  await replayBtn.scrollIntoViewIfNeeded();
  await page.waitForTimeout(500);
  await replayBtn.click();
  await page.waitForTimeout(1600);

  // Theme wipe dark -> light -> dark
  await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'smooth' }));
  await page.waitForTimeout(800);
  await setTheme(page, 'light');
  await page.waitForTimeout(900);
  await setTheme(page, 'dark');
  await page.waitForTimeout(700);

  await finalizeVideo(ctx, page, '01-landing-vanta-lenis-transitions.webm');
}

// 4. Video 2: Dashboard Route Transitions, Sidebar Hover, Live Job Submission, Shared Element & Topology
{
  const ctx = await browser.newContext({
    viewport: { width: 1440, height: 900 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 1440, height: 900 } },
  });
  const page = await ctx.newPage();
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(900);

  const dashNav = page.getByRole('navigation', { name: 'Dashboard navigation' });

  // Hover sidebar items deliberately, then navigate
  for (const name of [/Jobs/i, /Workers/i, /Cluster/i, /Events/i, /Settings/i]) {
    const link = dashNav.getByRole('link', { name });
    await link.hover();
    await page.waitForTimeout(350);
  }

  // Navigate to Jobs, submit live job, open Job Details (shared-element)
  await dashNav.getByRole('link', { name: /Jobs/i }).click();
  await page.waitForTimeout(700);
  await page.getByRole('main').getByRole('button', { name: /Submit Job/i }).click();
  await page.getByText('9,592 primes').first().waitFor({ timeout: 25000 });
  await page.waitForTimeout(700);
  await page.getByRole('button', { name: /Open Full Execution Explorer/i }).click();
  await page.getByText('Tasks & Attempts').waitFor({ timeout: 10000 });
  await page.waitForTimeout(900);

  // Workers -> Cluster Topology zoom/fit -> Events expand -> Settings theme wipe
  await dashNav.getByRole('link', { name: /Workers/i }).click();
  await page.waitForTimeout(750);
  await dashNav.getByRole('link', { name: /Cluster/i }).click();
  await page.waitForTimeout(750);
  await page.getByRole('button', { name: 'Zoom in' }).click();
  await page.waitForTimeout(450);
  await page.getByRole('button', { name: /Fit/i }).click();
  await page.waitForTimeout(550);

  await dashNav.getByRole('link', { name: /Events/i }).click();
  await page.waitForTimeout(700);
  const exp = page.getByRole('button', { name: /Expand event details/i }).first();
  if (await exp.count()) {
    await exp.click();
    await page.waitForTimeout(550);
  }

  await dashNav.getByRole('link', { name: /Settings/i }).click();
  await page.waitForTimeout(700);
  await setTheme(page, 'light');
  await page.waitForTimeout(900);

  await finalizeVideo(ctx, page, '02-dashboard-routes-and-workload.webm');
}

// 5. Video 3: Mobile Navigation & Swipe + Reduced Motion
{
  const ctx = await browser.newContext({
    viewport: { width: 390, height: 844 },
    storageState: authStatePath,
    recordVideo: { dir: videoDir, size: { width: 390, height: 844 } },
  });
  const page = await ctx.newPage();
  await page.goto(`${baseURL}/app`, { waitUntil: 'networkidle' });
  await page.getByText('Submitted Jobs').waitFor({ timeout: 10000 });
  await page.waitForTimeout(600);

  await page.getByRole('button', { name: /Open navigation menu/i }).click();
  await page.waitForTimeout(600);
  await page.getByRole('navigation', { name: 'Dashboard navigation' }).getByRole('link', { name: /Settings/i }).click();
  await page.waitForTimeout(700);

  // Enable reduced motion
  const rmBox = page.getByRole('checkbox', { name: /Enable Reduced Motion/i });
  await rmBox.click();
  await page.waitForTimeout(700);

  // Navigate to Jobs on mobile
  await page.getByRole('button', { name: /Open navigation menu/i }).click();
  await page.waitForTimeout(500);
  await page.getByRole('navigation', { name: 'Dashboard navigation' }).getByRole('link', { name: /Jobs/i }).click();
  await page.waitForTimeout(900);

  await finalizeVideo(ctx, page, '03-mobile-and-reduced-motion.webm');
}

await browser.close();
if (fs.existsSync(authStatePath)) fs.unlinkSync(authStatePath);

if (consoleErrors.length > 0 || pageErrors.length > 0) {
  console.error('Console errors:', consoleErrors);
  console.error('Page errors:', pageErrors);
  process.exit(1);
}

console.log(JSON.stringify({ ok: true, axeResults, consoleErrors: 0, pageErrors: 0 }));

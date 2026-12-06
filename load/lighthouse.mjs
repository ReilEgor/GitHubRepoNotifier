// Summarises the Lighthouse runs of make lighthouse (docs/spec/performance.md, "Веб-сторінка"): the median of every
// metric per preset, the findings, and the limits of NFR-26 on the mobile preset. Writes summary.md next to the
// reports and exits with 1 when a limit is not met.
//
//   node load/lighthouse.mjs <report dir> <commit>
import { readdirSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const [dir, commit = 'dev'] = process.argv.slice(2);
if (!dir) {
  console.error('usage: node load/lighthouse.mjs <report dir> <commit>');
  process.exit(2);
}

/** The limits of NFR-26, checked on the mobile preset: the "good" thresholds of web-vitals. */
const limits = [
  { key: 'performance', label: 'Performance', min: 90 },
  { key: 'accessibility', label: 'Accessibility', min: 90 },
  { key: 'lcp', label: 'LCP, мс', max: 2500 },
  { key: 'cls', label: 'CLS', max: 0.1 },
  { key: 'tbt', label: 'TBT, мс', max: 200 },
];

const metrics = [
  { key: 'performance', label: 'Performance', read: (r) => r.categories.performance.score * 100 },
  { key: 'accessibility', label: 'Accessibility', read: (r) => r.categories.accessibility.score * 100 },
  { key: 'bestPractices', label: 'Best Practices', read: (r) => r.categories['best-practices'].score * 100 },
  { key: 'lcp', label: 'LCP, мс', read: (r) => r.audits['largest-contentful-paint'].numericValue },
  { key: 'fcp', label: 'FCP, мс', read: (r) => r.audits['first-contentful-paint'].numericValue },
  { key: 'tbt', label: 'TBT, мс', read: (r) => r.audits['total-blocking-time'].numericValue },
  { key: 'cls', label: 'CLS', read: (r) => r.audits['cumulative-layout-shift'].numericValue },
  { key: 'bytes', label: 'Передано, байт', read: (r) => r.audits['total-byte-weight'].numericValue },
];

function median(values) {
  const sorted = [...values].sort((a, b) => a - b);
  const mid = Math.floor(sorted.length / 2);
  return sorted.length % 2 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2;
}

function format(key, value) {
  if (key === 'cls') return value.toFixed(3);
  return Math.round(value).toString();
}

const presets = {};
for (const file of readdirSync(dir).filter((f) => f.endsWith('.report.json')).sort()) {
  const preset = file.split('-')[0];
  (presets[preset] ??= []).push(JSON.parse(readFileSync(join(dir, file), 'utf8')));
}
if (!presets.mobile || !presets.desktop) {
  console.error(`error: ${dir} has no reports of both presets`);
  process.exit(1);
}

const lines = [`# Lighthouse: веб-сторінка, ${commit}`, ''];
const medians = {};
for (const [preset, reports] of Object.entries(presets)) {
  medians[preset] = Object.fromEntries(metrics.map((m) => [m.key, median(reports.map(m.read))]));
}
const version = presets.mobile[0].lighthouseVersion;
lines.push(`Lighthouse ${version}, медіана ${presets.mobile.length} прогонів на кожен пресет.`, '');
lines.push('| Метрика | Мобільний | Десктоп |', '|---|---|---|');
for (const m of metrics) {
  lines.push(`| ${m.label} | ${format(m.key, medians.mobile[m.key])} | ${format(m.key, medians.desktop[m.key])} |`);
}

lines.push('', '## Межі NFR-26 (мобільний пресет)', '', '| Метрика | Межа | Значення | |', '|---|---|---|---|');
let failed = false;
for (const l of limits) {
  const value = medians.mobile[l.key];
  const ok = l.min !== undefined ? value >= l.min : value <= l.max;
  failed ||= !ok;
  const bound = l.min !== undefined ? `≥ ${l.min}` : `≤ ${l.max}`;
  lines.push(`| ${l.label} | ${bound} | ${format(l.key, value)} | ${ok ? 'так' : '**ні**'} |`);
}

// The findings: every audit that is not passed in any run of any preset, as Lighthouse names it.
lines.push('', '## Знахідки (Opportunities, Diagnostics та інші аудити нижче 0,9)', '');
const findings = new Map();
for (const [preset, reports] of Object.entries(presets)) {
  for (const r of reports) {
    for (const a of Object.values(r.audits)) {
      if (a.score === null || a.score >= 0.9 || a.scoreDisplayMode === 'informative') continue;
      const entry = findings.get(a.id) ?? { title: a.title, presets: new Set(), score: a.score };
      entry.presets.add(preset);
      entry.score = Math.min(entry.score, a.score);
      findings.set(a.id, entry);
    }
  }
}
if (findings.size === 0) {
  lines.push('Немає.');
} else {
  for (const [id, f] of findings) {
    lines.push(`- \`${id}\` — ${f.title} (${[...f.presets].join(', ')}; найнижча оцінка ${f.score})`);
  }
}

const summary = lines.join('\n') + '\n';
writeFileSync(join(dir, 'summary.md'), summary);
process.stdout.write(summary);
console.log(`report: ${join(dir, 'summary.md')}`);
if (failed) {
  console.error('error: the page misses a limit of NFR-26');
  process.exit(1);
}

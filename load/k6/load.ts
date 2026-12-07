// The load scenarios L1…L5 and the load profiles of docs/spec/performance.md, run by k6 inside the load environment
// (scripts/check.sh load and profile). Every scenario has its own arrival rate, so the mix does not depend on how fast
// the system answers. The data of every iteration is computed from its number by the formulas of load/seed/, so a run
// sends the same requests every time and never reads the database.
import http from 'k6/http';
import { check } from 'k6';
import crypto from 'k6/crypto';
import exec from 'k6/execution';
import { SharedArray } from 'k6/data';
import { Counter } from 'k6/metrics';

const baseURL = __ENV.BASE_URL ?? 'http://subscription:8080';
const apiKey = __ENV.APP_API_KEY ?? '';
const profile = __ENV.LOAD_PROFILE ?? 'base';
const runName = __ENV.LOAD_RUN ?? 'run';
/** Requests per second of L1, L2, L4 and L5 together, in the base profile. */
const totalRate = Number(__ENV.LOAD_RATE ?? 20);
const warmupS = Number(__ENV.LOAD_WARMUP_S ?? 30);
const durationS = Number(__ENV.LOAD_DURATION_S ?? 180);
/** Requests per second of L3 in every profile: each costs two GitHub requests of the token's limit. */
const l3Rate = Number(__ENV.LOAD_L3_RATE ?? 1);

/** The stress profile: total rate of every step, one minute each. */
const stressSteps = [20, 40, 80, 160, 320];
const stressStepS = 60;

// The sizes of load/seed/subscription.sql.
const seedUsers = 100_000;
const seedRepositories = 2_000;

/** The share of the total rate each scenario gets; L3 has a fixed rate of its own. */
const shares: Record<string, number> = { L1: 0.5, L2: 0.25, L4: 0.15, L5: 0.1 };
const scenarioNames = ['L1', 'L2', 'L3', 'L4', 'L5'];

/** The real public repositories with a release, one per line; L3 subscribes to the next one each time. */
const repositories = new SharedArray('repositories', () =>
  open('../data/repos.txt')
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '' && !line.startsWith('#')),
);

const status429 = new Counter('status_429');
const status503 = new Counter('status_503');

/** The token of seed subscription id: md5('sub-' || id)::uuid. */
function seedToken(id: number): string {
  const h = crypto.md5(`sub-${id}`, 'hex');
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`;
}

/** Spreads iteration numbers over 1..size without randomness, so two runs ask for the same rows. */
function spread(iteration: number, size: number, step: number): number {
  return ((iteration * step) % size) + 1;
}

/** The number of this iteration among all iterations of the scenario, past the scenario's offset. */
function iterationIndex(): number {
  return Number(__ENV.OFFSET ?? 0) + exec.scenario.iterationInTest;
}

/** The stress step the request belongs to, as a tag; the base profile has a single step. */
function stepTag(startedAt: number): string {
  if (profile !== 'stress') {
    return 'all';
  }
  const step = Math.min(Math.floor((Date.now() - startedAt) / 1000 / stressStepS), stressSteps.length - 1);
  return String(step + 1);
}

/**
 * The tags of one request. k6 adds the scenario tag to every metric by itself; the step tag goes to the HTTP metrics
 * through the request and to the checks and the status counters explicitly. name groups the URLs with tokens.
 */
function tagsOf(name: string, startedAt: number): { name: string; step: string } {
  return { name, step: stepTag(startedAt) };
}

/** Counts the answers that mean a broken environment (429: the rate limit is on) or a failed dependency (503). */
function record(res: { status: number }, tags: { step: string }): void {
  if (res.status === 429) {
    status429.add(1, { step: tags.step });
  }
  if (res.status === 503) {
    status503.add(1, { step: tags.step });
  }
}

function params(tags: { name: string; step: string }, withKey: boolean): object {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' };
  if (withKey) {
    headers['X-API-Key'] = apiKey;
  }
  return { headers, tags, timeout: '30s' };
}

// L1: a seed user looks at their subscriptions.
export function listSubscriptions(data: { startedAt: number }): void {
  const tags = tagsOf('list', data.startedAt);
  const user = spread(iterationIndex(), seedUsers, 7919);
  const res = http.get(`${baseURL}/api/v1/subscriptions?email=user${user}%40load.test`, params(tags, true));
  record(res, tags);
  check(res, {
    'status is 200': (r) => r.status === 200,
    'the list is not empty': (r) => r.status === 200 && (r.json('total') as number) > 0,
  }, { step: tags.step });
}

// L2: a new email subscribes to a repository the system already knows.
export function subscribeKnown(data: { startedAt: number }): void {
  const tags = tagsOf('subscribe', data.startedAt);
  const i = iterationIndex();
  const repository = spread(i, seedRepositories, 131);
  const body = JSON.stringify({
    email: `load-${exec.scenario.name}-${i}@load.test`,
    repository: `load-owner-${repository}/repo-${repository}`,
  });
  const res = http.post(`${baseURL}/api/v1/subscribe`, body, params(tags, true));
  record(res, tags);
  check(res, { 'status is 202': (r) => r.status === 202 }, { step: tags.step });
}

// L3: a new email subscribes to a real repository the system does not know yet, which tracking checks on GitHub.
export function subscribeNew(data: { startedAt: number }): void {
  const tags = tagsOf('subscribe', data.startedAt);
  const i = iterationIndex();
  const body = JSON.stringify({
    email: `load-${exec.scenario.name}-${i}@load.test`,
    repository: repositories[i % repositories.length],
  });
  const res = http.post(`${baseURL}/api/v1/subscribe`, body, params(tags, true));
  record(res, tags);
  check(res, { 'status is 202': (r) => r.status === 202 }, { step: tags.step });
}

// L4: an unconfirmed seed subscription is confirmed; ids 5, 10, 15… each once.
export function confirm(data: { startedAt: number }): void {
  const tags = tagsOf('confirm', data.startedAt);
  const id = 5 * (iterationIndex() + 1);
  const res = http.get(`${baseURL}/api/v1/confirm/${seedToken(id)}`, params(tags, false));
  record(res, tags);
  check(res, { 'status is 200': (r) => r.status === 200 }, { step: tags.step });
}

// L5: a confirmed seed subscription is cancelled; the ids that are not multiples of five, each once, so the set never
// meets the one of L4.
export function unsubscribe(data: { startedAt: number }): void {
  const tags = tagsOf('unsubscribe', data.startedAt);
  const k = iterationIndex();
  const id = k + Math.floor(k / 4) + 1;
  const res = http.get(`${baseURL}/api/v1/unsubscribe/${seedToken(id)}`, params(tags, false));
  record(res, tags);
  check(res, { 'status is 200': (r) => r.status === 200 }, { step: tags.step });
}

const exported: Record<string, string> = {
  L1: 'listSubscriptions',
  L2: 'subscribeKnown',
  L3: 'subscribeNew',
  L4: 'confirm',
  L5: 'unsubscribe',
};

/** Pre-allocated and maximal virtual users for a rate: enough for answers up to 2 s, room for up to 10 s. */
function vus(ratePerS: number): { preAllocatedVUs: number; maxVUs: number } {
  return { preAllocatedVUs: Math.max(2, Math.ceil(ratePerS * 2)), maxVUs: Math.max(10, Math.ceil(ratePerS * 10)) };
}

function constant(name: string, ratePerS: number, startS: number, durS: number, offset: number): object {
  return {
    executor: 'constant-arrival-rate',
    exec: exported[name],
    // The rate is per minute, so a fractional rate per second stays exact.
    rate: Math.round(ratePerS * 60),
    timeUnit: '1m',
    startTime: `${startS}s`,
    duration: `${durS}s`,
    env: { OFFSET: String(offset) },
    ...vus(ratePerS),
  };
}

function rateOf(name: string, total: number): number {
  return name === 'L3' ? l3Rate : total * (shares[name] ?? 0);
}

/**
 * The base profile: a warm-up that fills the connection pools, the plan cache and the GitHub cache, then the steady
 * phase. The warm-up runs as scenarios of its own (warmup_L1…), so only L1…L5 count; its offsets keep the tokens of
 * L4 and L5 and the repositories of L3 apart from those of the steady phase.
 */
function baseScenarios(): Record<string, object> {
  const scenarios: Record<string, object> = {};
  for (const name of scenarioNames) {
    const rate = rateOf(name, totalRate);
    if (rate <= 0) {
      continue;
    }
    const warmupIterations = Math.ceil(rate * warmupS) + 10;
    if (warmupS > 0) {
      scenarios[`warmup_${name}`] = constant(name, rate, 0, warmupS, 0);
    }
    scenarios[name] = constant(name, rate, warmupS, durationS, warmupS > 0 ? warmupIterations : 0);
  }
  return scenarios;
}

/** The stress profile: the total rate steps up every minute; L3 keeps its rate. */
function stressScenarios(): Record<string, object> {
  const scenarios: Record<string, object> = {};
  const totalS = stressSteps.length * stressStepS;
  for (const name of scenarioNames) {
    if (name === 'L3') {
      scenarios[name] = constant(name, l3Rate, 0, totalS, 0);
      continue;
    }
    const stages: { duration: string; target: number }[] = [];
    stressSteps.forEach((total, i) => {
      const target = Math.round(rateOf(name, total) * 60);
      if (i > 0) {
        stages.push({ duration: '1s', target });
      }
      stages.push({ duration: `${i === 0 ? stressStepS : stressStepS - 1}s`, target });
    });
    const peak = rateOf(name, stressSteps[stressSteps.length - 1] ?? 0);
    scenarios[name] = {
      executor: 'ramping-arrival-rate',
      exec: exported[name],
      startRate: Math.round(rateOf(name, stressSteps[0] ?? 0) * 60),
      timeUnit: '1m',
      stages,
      env: { OFFSET: '0' },
      ...vus(peak),
    };
  }
  return scenarios;
}

/** The tag sets every number of the report is kept for: every scenario, and in the stress profile every step. */
function reportKeys(): { scenario: string; step: string; selector: string }[] {
  const steps = profile === 'stress' ? stressSteps.map((_, i) => String(i + 1)) : ['all'];
  const keys = [];
  for (const scenario of scenarioNames) {
    for (const step of steps) {
      keys.push({ scenario, step, selector: `{scenario:${scenario},step:${step}}` });
    }
  }
  return keys;
}

/** A threshold that always holds: k6 keeps a sub-metric only for the tag sets a threshold names. */
function thresholds(): Record<string, string[]> {
  const result: Record<string, string[]> = {};
  for (const { selector } of reportKeys()) {
    result[`http_req_duration${selector}`] = ['max>=0'];
    result[`http_reqs${selector}`] = ['count>=0'];
    result[`http_req_failed${selector}`] = ['rate>=0'];
    result[`checks${selector}`] = ['rate>=0'];
    result[`status_429${selector}`] = ['count>=0'];
    result[`status_503${selector}`] = ['count>=0'];
  }
  return result;
}

export const options = {
  scenarios: profile === 'stress' ? stressScenarios() : baseScenarios(),
  thresholds: thresholds(),
  summaryTrendStats: ['min', 'avg', 'p(50)', 'p(95)', 'p(99)', 'max'],
};

export function setup(): { startedAt: number } {
  const res = http.get(`${baseURL}/version`);
  if (res.status !== 200) {
    throw new Error(`/version answered ${res.status}`);
  }
  return { startedAt: Date.now() };
}

type MetricValues = Record<string, number>;
type SummaryData = { metrics: Record<string, { values: MetricValues } | undefined> };

function value(data: SummaryData, metric: string, stat: string): number {
  return data.metrics[metric]?.values[stat] ?? 0;
}

/** Writes the full k6 summary and one tab-separated line per scenario (and step), which scripts/check.sh aggregates. */
export function handleSummary(data: SummaryData): Record<string, string> {
  const header = 'scenario\tstep\tp50_ms\tp95_ms\tp99_ms\tmax_ms\trequests\tfailed_rate\tchecks_failed_rate\tstatus_429\tstatus_503';
  const lines = [header];
  for (const { scenario, step, selector } of reportKeys()) {
    const requests = value(data, `http_reqs${selector}`, 'count');
    if (requests === 0) {
      continue;
    }
    lines.push([
      scenario,
      step,
      value(data, `http_req_duration${selector}`, 'p(50)').toFixed(2),
      value(data, `http_req_duration${selector}`, 'p(95)').toFixed(2),
      value(data, `http_req_duration${selector}`, 'p(99)').toFixed(2),
      value(data, `http_req_duration${selector}`, 'max').toFixed(2),
      String(requests),
      value(data, `http_req_failed${selector}`, 'rate').toFixed(4),
      (1 - value(data, `checks${selector}`, 'rate')).toFixed(4),
      String(value(data, `status_429${selector}`, 'count')),
      String(value(data, `status_503${selector}`, 'count')),
    ].join('\t'));
  }
  const table = lines.join('\n') + '\n';
  return {
    stdout: table,
    [`/reports/${runName}.tsv`]: table,
    [`/reports/${runName}.json`]: JSON.stringify(data, null, 2),
  };
}

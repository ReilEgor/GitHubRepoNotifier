# Lighthouse: веб-сторінка, a9ed65650d2538877a0a1dcbf2a542e43f2a607f

Lighthouse 13.7.0, медіана 3 прогонів на кожен пресет.

| Метрика | Мобільний | Десктоп |
|---|---|---|
| Performance | 100 | 100 |
| Accessibility | 100 | 100 |
| Best Practices | 100 | 100 |
| LCP, мс | 753 | 203 |
| FCP, мс | 753 | 203 |
| TBT, мс | 0 | 0 |
| CLS | 0.036 | 0.006 |
| Передано, байт | 17978 | 17978 |

## Межі NFR-26 (мобільний пресет)

| Метрика | Межа | Значення | |
|---|---|---|---|
| Performance | ≥ 90 | 100 | так |
| Accessibility | ≥ 90 | 100 | так |
| LCP, мс | ≤ 2500 | 753 | так |
| CLS | ≤ 0.1 | 0.036 | так |
| TBT, мс | ≤ 200 | 0 | так |

## Знахідки (Opportunities, Diagnostics та інші аудити нижче 0,9)

- `unminified-javascript` — Minify JavaScript (desktop, mobile; найнижча оцінка 0.5)
- `document-latency-insight` — Document request latency (desktop, mobile; найнижча оцінка 0.5)
- `network-dependency-tree-insight` — Network dependency tree (desktop, mobile; найнижча оцінка 0)
- `render-blocking-insight` — Render-blocking requests (desktop, mobile; найнижча оцінка 0)
- `max-potential-fid` — Max Potential First Input Delay (mobile; найнижча оцінка 0.77)

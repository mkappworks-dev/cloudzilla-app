# Insights: periods that do not match, sparklines on different scales

Created: 2026-12-22
Category: bug
Status: done

From the wave 15 re-score (audit.md, "Wave 15 re-score"): Codex findings 11 and 12; Claude shard 1 (25) and shard 5 (28
and 29). States `pulse`, `pulse-zero-lines`, `contributors`, `contributors-zero-lines`.

## Problem

Pulse puts 30-day totals beside five-week charts and an all-time contributor list. Each contributor sparkline has its
own scale, given only in small text, so equal spikes mean different counts.

## Scope

- Charts and totals cover the same dated period
- One scale for all contributors, or a peak label per row

## Acceptance criteria

- [x] Each Pulse figure states its dates
- [x] Two rows with different peaks look different
- [x] Mock and real match in both themes

## Comments

Claude (2026-12-22): every Pulse figure now covers the same five calendar weeks (UTC) as the charts and names the dates; the commit total was
already the five-week sum under a "last 30 days" label. Contributor sparklines share one scale, given in the column
heading, and each row states its own peak.

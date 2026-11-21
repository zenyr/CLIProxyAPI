import { expect, test } from 'bun:test';
import { grokInstant, grokPrimaryPeriod } from './grokPeriod';

test('preserves nanoseconds and timezone equivalence', () => {
  const a = grokInstant('2026-11-21T07:12:17.128629000Z');
  expect(a).toBe(grokInstant('2026-11-21T16:12:17.128629+09:00'));
  expect(a).not.toBe(grokInstant('2026-11-21T07:12:17.128999999Z'));
  expect(grokInstant('2026-02-30T00:00:00Z')).toBeNull();
  expect(grokInstant('2026-11-21T07:12:17.1234567890Z')).toBeNull();
});

test('never borrows billing boundaries for incomplete current periods', () => {
  const start = '2026-11-21T07:12:17.128629Z';
  const end = '2026-11-28T07:12:17.128629Z';
  expect(
    grokPrimaryPeriod({ currentPeriod: { type: 'weekly', end }, billingPeriodStart: start })
  ).toBeUndefined();
  expect(grokPrimaryPeriod({ currentPeriod: { type: 'weekly', start, end } })).toEqual({
    type: 'weekly',
    startNs: grokInstant(start)!.toString(),
    endNs: grokInstant(end)!.toString(),
  });
});

test('accepts supported weekly values case-insensitively', () => {
  for (const type of ['weekly', 'WEEKLY', 'USAGE_PERIOD_TYPE_WEEKLY']) {
    expect(
      grokPrimaryPeriod({
        currentPeriod: { type, start: '2026-11-21T07:12:17Z', end: '2026-11-28T07:12:17Z' },
      })?.type
    ).toBe('weekly');
  }
});

import { expect, test } from 'bun:test';
import { quotaDisplayName, quotaObservationTime } from './quotaDisplay';

test('quota display hides internal classification and keeps useful labels', () => {
  expect(quotaDisplayName('provider_field', '5h')).toBe('5h');
  expect(quotaDisplayName('duration', 'weekly')).toBe('7d');
  expect(quotaDisplayName('five_hour')).toBe('5h');
  expect(quotaDisplayName('seven_day')).toBe('7d');
  expect(quotaDisplayName('Custom allowance', '5h')).toBe('Custom allowance');
});

test('observation timestamp is formatted as local time, not a numeric metric', () => {
  const seconds = 1795075200;
  expect(quotaObservationTime('observed_at', seconds, 's')).toBe(new Date(seconds * 1000).toLocaleString());
  expect(quotaObservationTime('tokens', seconds, 's')).toBeNull();
});

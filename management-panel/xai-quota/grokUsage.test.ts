import { describe, expect, test } from 'bun:test';
import { parseGrokUsage } from './grokUsage';

const sample = Uint8Array.from(
  Buffer.from(
    '00000000440a4212001a00220b08d18885d8061088f2aa3d2a0b08d1fda9d8061088f2aa3d421c0802120b08d18885d8061088f2aa3d1a0b08d1fda9d8061088f2aa3d580162006801800000000f677270632d7374617475733a300d0a',
    'hex'
  )
);
const now = Date.parse('2026-11-22T00:00:00Z');
const config = [...sample.slice(7, 73)];
const trailer = (text: string) => {
  const bytes = new TextEncoder().encode(text);
  return [128, 0, 0, 0, bytes.length, ...bytes];
};
const frame = (payload: number[], status = 'grpc-status:0\r\n') =>
  Uint8Array.from([0, 0, 0, 0, payload.length, ...payload, ...trailer(status)]);
const configFrame = (fields: number[], status?: string) =>
  frame([10, fields.length, ...fields], status);
const period = {
  periodType: 'weekly',
  periodStartNs: BigInt(Date.parse('2026-11-21T07:12:17Z')) * 1000000n + 128629000n,
  periodEndNs: BigInt(Date.parse('2026-11-28T07:12:17Z')) * 1000000n + 128629000n,
};

describe('Grok usage', () => {
  test('does not treat an omitted percentage as zero', () => {
    expect(parseGrokUsage(sample, now)).toBeNull();
    expect(parseGrokUsage(sample, Date.parse('2026-11-20T00:00:00Z'))).toBeNull();
    expect(parseGrokUsage(sample, Date.parse('2026-11-29T00:00:00Z'))).toBeNull();
  });
  test('reads a wire percentage with its period', () => {
    expect(parseGrokUsage(configFrame([...config, 13, 0, 0, 200, 65]), now)).toEqual({
      percent: 25,
      ...period,
    });
  });
  test('rejects missing periods, duplicate configs, invalid floats, and truncation', () => {
    for (const bytes of [
      frame([10, 0]),
      frame([10, 0, 10, 0]),
      configFrame([...config, 13, 0, 0, 192, 127]),
      sample.slice(0, -1),
    ]) {
      expect(parseGrokUsage(bytes, now)).toBeNull();
    }
  });
  test('rejects absent trailers and invalid observation clocks', () => {
    expect(parseGrokUsage(sample.slice(0, -20), now)).toBeNull();
    expect(parseGrokUsage(sample, NaN)).toBeNull();
  });
  test('validates every trailer line and normalizes status names', () => {
    for (const status of [
      'grpc-status:7\r\n',
      'grpc-status:0\r\nGrpc-Status:7\r\n',
      'grpc-status:0\r\ngrpc-status:\r\n',
      'grpc-status:0\r\nbroken\r\n',
      'grpc-status:0\r\nGrpc-Status:0\r\n',
    ]) {
      expect(parseGrokUsage(configFrame(config, status), now)).toBeNull();
    }
    expect(
      parseGrokUsage(configFrame([...config, 13, 0, 0, 200, 65], 'Grpc-Status: 0\r\n'), now)
        ?.percent
    ).toBe(25);
  });
  test('validates all declared nested messages', () => {
    const malformedAmount = [...config.slice(0, 2), 18, 1, 8, ...config.slice(2)];
    expect(parseGrokUsage(configFrame(malformedAmount), now)).toBeNull();
    expect(parseGrokUsage(configFrame([...config, 50, 3, 10, 1, 8]), now)).toBeNull();
    expect(
      parseGrokUsage(configFrame([...config, 13, 0, 0, 200, 65, 122, 1, 8]), now)?.percent
    ).toBe(25);
  });
});

test('rejects invalid nested fixed32 values', () => {
  expect(parseGrokUsage(configFrame([...config, 50, 5, 13, 0, 0, 200, 65]), now)).toBeNull();
});

test('rejects out-of-range period timestamps', () => {
  const varint = (value: number) => {
    const bytes: number[] = [];
    do {
      const low = value % 128;
      value = Math.floor(value / 128);
      bytes.push(low + (value ? 128 : 0));
    } while (value);
    return bytes;
  };
  const message = (tag: number, bytes: number[]) => [tag, bytes.length, ...bytes];
  const invalidPeriod = [
    8,
    2,
    ...message(18, [8, ...varint(1)]),
    ...message(26, [8, ...varint(4102444800)]),
  ];
  expect(parseGrokUsage(configFrame(message(66, invalidPeriod)), now)).toBeNull();
});

test('rejects a timestamp scalar encoded with the wrong wire type', () => {
  expect(parseGrokUsage(configFrame([...config, 34, 3, 10, 1, 0]), now)).toBeNull();
});

test('rejects periods beginning one nanosecond after the observation', () => {
  const varint = (value: number) => {
    const bytes: number[] = [];
    do {
      const low = value % 128;
      value = Math.floor(value / 128);
      bytes.push(low + (value ? 128 : 0));
    } while (value);
    return bytes;
  };
  const message = (tag: number, bytes: number[]) => [tag, bytes.length, ...bytes];
  const period = [
    8,
    2,
    ...message(18, [8, ...varint(now / 1000), 16, 1]),
    ...message(26, [8, ...varint(now / 1000 + 604800)]),
  ];
  expect(parseGrokUsage(configFrame(message(66, period)), now)).toBeNull();
});

test('rejects invalid nanos in every declared timestamp, including unused billing fields', () => {
  const invalid = [8, 209, 136, 133, 216, 6, 16, 128, 148, 235, 220, 3];
  expect(parseGrokUsage(configFrame([...config, 34, invalid.length, ...invalid]), now)).toBeNull();
  expect(parseGrokUsage(configFrame([...config, 42, invalid.length, ...invalid]), now)).toBeNull();
});

test('rejects reversed auxiliary ranges and conflicting singular timestamps', () => {
  const start = config.slice(6, 17);
  const end = config.slice(19, 30);
  const reversed = [...config.slice(0, 4), 34, 11, ...end, 42, 11, ...start, ...config.slice(30)];
  expect(parseGrokUsage(configFrame(reversed), now)).toBeNull();
  expect(parseGrokUsage(configFrame([...config, 34, 11, ...end]), now)).toBeNull();
  const history = [26, 28, 8, 2, 18, 11, ...end, 26, 11, ...start];
  expect(parseGrokUsage(configFrame([...config, 50, history.length, ...history]), now)).toBeNull();
  const validHistory = [26, 28, 8, 2, 18, 11, ...start, 26, 11, ...end];
  expect(
    parseGrokUsage(
      configFrame([...config, 13, 0, 0, 200, 65, 50, validHistory.length, ...validHistory]),
      now
    )?.percent
  ).toBe(25);
});

test('does not infer zero when the response reports on-demand spending', () => {
  const spent = [...config.slice(0, 2), 26, 3, 8, 244, 3, ...config.slice(4)];
  expect(parseGrokUsage(configFrame(spent), now)).toBeNull();
});

test('accepts an explicit zero percentage', () => {
  expect(parseGrokUsage(configFrame([...config, 13, 0, 0, 0, 0]), now)).toEqual({
    percent: 0,
    ...period,
  });
});

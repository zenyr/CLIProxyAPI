export interface GrokUsage {
  percent: number;
  periodType: 'weekly' | 'monthly';
  periodStartNs: bigint;
  periodEndNs: bigint;
}

type Field = { number: number; wire: number; value: number | Uint8Array };

function fields(bytes: Uint8Array): Field[] {
  let offset = 0;
  const result: Field[] = [];
  const varint = () => {
    let value = 0n;
    for (let i = 0; i < 10; i++) {
      if (offset >= bytes.length) throw new Error('Truncated protobuf');
      const byte = bytes[offset++];
      if (i === 9 && byte > 1) throw new Error('Overflowing protobuf');
      value |= BigInt(byte & 127) << BigInt(i * 7);
      if (!(byte & 128)) return value;
    }
    throw new Error('Invalid protobuf');
  };
  while (offset < bytes.length) {
    const tag = varint();
    const number = Number(tag >> 3n);
    const wire = Number(tag & 7n);
    if (number < 1 || number > 536870911 || (number >= 19000 && number <= 19999)) {
      throw new Error('Invalid protobuf field');
    }
    if (wire === 0) {
      const value = varint();
      result.push({ number, wire, value: Number(value) });
      continue;
    }
    const length = wire === 2 ? Number(varint()) : wire === 5 ? 4 : wire === 1 ? 8 : -1;
    if (length < 0 || !Number.isSafeInteger(length) || length > bytes.length - offset) {
      throw new Error('Invalid protobuf length');
    }
    result.push({ number, wire, value: bytes.slice(offset, offset + length) });
    offset += length;
  }
  return result;
}

function unique(items: Field[], number: number, wire: number): Field | undefined {
  const matches = items.filter((item) => item.number === number);
  if (matches.length > 1 || matches.some((item) => item.wire !== wire)) {
    throw new Error('Ambiguous protobuf field');
  }
  return matches[0];
}

function message(items: Field[], number: number): Field[] | undefined {
  const field = unique(items, number, 2);
  return field ? fields(field.value as Uint8Array) : undefined;
}

function timestamp(items: Field[] | undefined): bigint | undefined {
  if (!items) return undefined;
  const seconds = unique(items, 1, 0)?.value;
  const nanos = unique(items, 2, 0)?.value ?? 0;
  if (
    typeof seconds !== 'number' ||
    !Number.isSafeInteger(seconds) ||
    seconds < 1700000000 ||
    seconds > 2100000000 ||
    typeof nanos !== 'number' ||
    nanos < 0 ||
    nanos > 999999999
  )
    return undefined;
  return BigInt(seconds) * 1000000000n + BigInt(nanos);
}

const messagePaths = new Set([
  '1',
  '1.2',
  '1.3',
  '1.4',
  '1.5',
  '1.6',
  '1.7',
  '1.8',
  '1.12',
  '1.6.1',
  '1.6.2',
  '1.6.3',
  '1.8.2',
  '1.8.3',
  '1.6.3.2',
  '1.6.3.3',
]);

const scalarWires = new Map<string, number>([
  ['1.1', 5],
  ['1.11', 0],
  ['1.13', 0],
  ['1.2.1', 0],
  ['1.3.1', 0],
  ['1.12.1', 0],
  ['1.7.1', 0],
  ['1.7.2', 5],
  ['1.8.1', 0],
  ['1.6.1.1', 0],
  ['1.6.1.2', 0],
  ['1.6.2.1', 0],
  ['1.6.3.1', 0],
]);
for (const path of ['1.4', '1.5', '1.8.2', '1.8.3', '1.6.3.2', '1.6.3.3']) {
  scalarWires.set(`${path}.1`, 0);
  scalarWires.set(`${path}.2`, 0);
}

const timestampPaths = new Set(['1.4', '1.5', '1.8.2', '1.8.3', '1.6.3.2', '1.6.3.3']);

function validateMessages(items: Field[], path = ''): void {
  if (timestampPaths.has(path) && timestamp(items) === undefined) {
    throw new Error('Invalid timestamp');
  }
  const seen = new Set<number>();
  for (const item of items) {
    const childPath = path ? `${path}.${item.number}` : String(item.number);
    const wire = scalarWires.get(childPath);
    if (
      (wire !== undefined || messagePaths.has(childPath)) &&
      seen.has(item.number) &&
      childPath !== '1.6' &&
      childPath !== '1.7'
    )
      throw new Error('Duplicate singular field');
    seen.add(item.number);
    if (wire !== undefined && item.wire !== wire) throw new Error('Invalid scalar wire type');
    if (messagePaths.has(childPath)) {
      if (item.wire !== 2) throw new Error('Invalid message wire type');
      validateMessages(fields(item.value as Uint8Array), childPath);
    }
  }
  const range = path === '1' ? [4, 5] : path === '1.8' || path === '1.6.3' ? [2, 3] : null;
  if (range) {
    const start = message(items, range[0]);
    const end = message(items, range[1]);
    if (start && end) {
      const startNs = timestamp(start);
      const endNs = timestamp(end);
      if (startNs === undefined || endNs === undefined || startNs >= endNs) {
        throw new Error('Invalid period range');
      }
    }
  }
}

function successfulTrailer(frame: Uint8Array): boolean {
  const text = new TextDecoder('utf-8', { fatal: true }).decode(frame);
  if (!text.endsWith('\r\n')) return false;
  let statusCount = 0;
  for (const line of text.slice(0, -2).split('\r\n')) {
    const colon = line.indexOf(':');
    if (colon < 1) return false;
    const name = line.slice(0, colon);
    const value = line.slice(colon + 1);
    if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(name) || !/^[\t\x20-\x7e]*$/.test(value)) {
      return false;
    }
    if (name.toLowerCase() === 'grpc-status') {
      statusCount++;
      if (value.trim() !== '0') return false;
    }
  }
  return statusCount === 1;
}

export function parseGrokUsage(bytes: Uint8Array, now: number): GrokUsage | null {
  try {
    if (bytes.length > 1048576 || !Number.isSafeInteger(now)) return null;
    let payload: Uint8Array | undefined;
    let offset = 0;
    let hasSuccessTrailer = false;
    while (offset < bytes.length) {
      if (bytes.length - offset < 5) return null;
      const flags = bytes[offset];
      const length = new DataView(bytes.buffer, bytes.byteOffset + offset + 1, 4).getUint32(0);
      offset += 5;
      if (length > bytes.length - offset) return null;
      const frame = bytes.slice(offset, offset + length);
      offset += length;
      if (flags === 0) {
        if (payload) return null;
        payload = frame;
      } else if (flags === 128) {
        if (!successfulTrailer(frame) || offset !== bytes.length) return null;
        hasSuccessTrailer = true;
      } else return null;
    }
    if (!payload || !hasSuccessTrailer) return null;
    const root = fields(payload);
    validateMessages(root);
    const config = message(root, 1);
    if (!config) return null;
    const period = message(config, 8);
    if (!period) return null;
    const type = unique(period, 1, 0)?.value;
    const start = timestamp(message(period, 2));
    const end = timestamp(message(period, 3));
    if (
      (type !== 1 && type !== 2) ||
      start === undefined ||
      end === undefined ||
      start > BigInt(now) * 1000000n ||
      end <= BigInt(now) * 1000000n
    )
      return null;
    const periodData = {
      periodType: type === 2 ? ('weekly' as const) : ('monthly' as const),
      periodStartNs: start,
      periodEndNs: end,
    };
    const percentField = unique(config, 1, 5);
    if (percentField) {
      const value = percentField.value as Uint8Array;
      const percent = new DataView(value.buffer, value.byteOffset, 4).getFloat32(0, true);
      return Number.isFinite(percent) && percent >= 0 && percent <= 100
        ? { percent, ...periodData }
        : null;
    }
    return null;
  } catch {
    return null;
  }
}

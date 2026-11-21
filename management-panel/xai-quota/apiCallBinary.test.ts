import { afterEach, expect, test } from 'bun:test';
import { apiClient } from '@/services/api/client';
import { apiCallApi } from '@/services/api/apiCall';
const original = apiClient.post;
afterEach(() => {
  apiClient.post = original;
});
test('preserves a base64 body that also parses as JSON', async () => {
  apiClient.post = (async () => ({
    status_code: 200,
    header: {},
    body_encoding: 'base64',
    body: 'null',
  })) as typeof apiClient.post;
  const result = await apiCallApi.request({ method: 'GET', url: 'https://example.invalid' });
  expect(result.body).toBe('null');
  expect(result.bodyText).toBe('null');
});

import test from 'node:test';
import assert from 'node:assert/strict';

import { ERROR_CODES, sanitizeUserMessageText } from './error.ts';

// AC-ERR-07: the exported frontend sanitizer must preserve safe Chinese text.
test('AC-ERR-07 sanitizer preserves normal Chinese and empty text', () => {
  // SPEC (frontend): empty/whitespace text returns `fallback || '操作失败，请稍后重试'`
  // (unlike the backend SanitizeUserMessage contract, which returns "" for "").
  assert.equal(sanitizeUserMessageText(''), '操作失败，请稍后重试');
  assert.equal(sanitizeUserMessageText('   '), '操作失败，请稍后重试');
  assert.equal(sanitizeUserMessageText('', '自定义兜底'), '自定义兜底');
  assert.equal(sanitizeUserMessageText('API Key 不能为空'), 'API Key 不能为空');
  assert.equal(sanitizeUserMessageText('笔记本不存在'), '笔记本不存在');
  assert.equal(sanitizeUserMessageText('向量维度不匹配: 配置 1024 维, 模型返回 1536 维'), '向量维度不匹配: 配置 1024 维, 模型返回 1536 维');
});

// AC-ERR-07: dangerous upstream text is mapped to the matching Chinese category.
test('AC-ERR-07 sanitizer maps quota auth and rate limit text', () => {
  assert.equal(
    sanitizeUserMessageText('Access denied: overdue-payment https://help.aliyun.com/error'),
    ERROR_CODES[40041],
  );
  assert.equal(sanitizeUserMessageText('status code: 401 invalid_api_key: Incorrect API key'), ERROR_CODES[40040]);
  assert.equal(sanitizeUserMessageText('status code: 429 rate_limit_exceeded: too many requests'), ERROR_CODES[40042]);
});

// AC-ERR-07: SQL, URL, JSON and network internals never reach the user.
test('AC-ERR-07 sanitizer replaces raw technical details with fallback', () => {
  const cases = [
    '请求失败 https://example.internal/private',
    'Error 1062: Duplicate entry',
    'status code: 400 Bad Request',
    'invalid character looking for beginning of value',
    'cannot unmarshal string into object',
    'dial tcp 10.0.0.1:6379: connection refused',
    'goroutine 1 [running]',
  ];
  for (const value of cases) {
    assert.equal(sanitizeUserMessageText(value), '操作失败，请稍后重试', value);
    assert.equal(sanitizeUserMessageText(value, '自定义兜底'), '自定义兜底', value);
  }
});

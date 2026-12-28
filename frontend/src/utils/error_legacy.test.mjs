import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

import { ERROR_CODES, getErrorMessage } from './error.ts';

// AC-ERR-07: network and timeout detection must precede generic error.message.
test('AC-ERR-07 maps ERR_NETWORK before generic message', () => {
  assert.equal(
    getErrorMessage({ code: 'ERR_NETWORK', message: 'Network Error' }, '操作失败'),
    '网络连接失败，请检查网络',
  );
});

test('AC-ERR-07 maps ECONNABORTED and timeout text before generic message', () => {
  assert.equal(
    getErrorMessage({ code: 'ECONNABORTED', message: 'timeout of 60000ms exceeded' }, '操作失败'),
    '请求超时，请稍后重试',
  );
  assert.equal(
    getErrorMessage({ message: 'timeout of 60000ms exceeded' }, '操作失败'),
    '请求超时，请稍后重试',
  );
});

test('AC-ERR-07 maps bare Network Error to Chinese', () => {
  assert.equal(getErrorMessage({ message: 'Network Error' }, '操作失败'), '网络连接失败，请检查网络');
});

// AC-ERR-07: backend data.message must not bypass the final safety net.
test('AC-ERR-07 sanitizes raw backend messages', () => {
  const cases = [
    '请求失败 https://example.internal/private',
    'Error 1062: Duplicate entry',
    '上游错误 status code: 400 Bad Request',
    'invalid character looking for beginning of value',
  ];
  for (const message of cases) {
    // SPEC: sanitize falls back to `fallback || '操作失败，请稍后重试'`; here fallback='操作失败'.
    const result = getErrorMessage({ response: { data: { message } } }, '操作失败');
    assert.equal(result, '操作失败', message);
    assert.doesNotMatch(result, /https?:\/\/|Error 1062|status code:|invalid character/i);
  }
  // Without an explicit fallback the default '操作失败，请稍后重试' applies.
  assert.equal(
    getErrorMessage({ response: { data: { message: 'Error 1062: Duplicate entry' } } }),
    '操作失败，请稍后重试',
  );
});

test('AC-ERR-07 preserves normal Chinese backend messages', () => {
  assert.equal(
    getErrorMessage({ response: { data: { message: '笔记本不存在' } } }, '操作失败'),
    '笔记本不存在',
  );
});

test('AC-ERR-07 maps known upstream categories in backend messages', () => {
  assert.equal(
    getErrorMessage({ response: { data: { message: 'Access denied: overdue-payment https://example.internal' } } }),
    ERROR_CODES[40041],
  );
  assert.equal(
    getErrorMessage({ response: { data: { message: 'status code: 401 invalid_api_key: Incorrect API key' } } }),
    ERROR_CODES[40040],
  );
  assert.equal(
    getErrorMessage({ response: { data: { message: 'status code: 429 rate_limit_exceeded: too many requests' } } }),
    ERROR_CODES[40042],
  );
});

test('AC-ERR-07 exposes the five new upstream error codes', () => {
  assert.match(ERROR_CODES[40040] || '', /认证失败|API Key/);
  assert.match(ERROR_CODES[40041] || '', /欠费/);
  assert.match(ERROR_CODES[40042] || '', /频繁|限流/);
  assert.match(ERROR_CODES[40043] || '', /上下文|内容过长/);
  assert.match(ERROR_CODES[40044] || '', /维度/);
});

// AC-ERR-07: defensive source invariants for UI paths without a DOM harness.
test('AC-ERR-07 unvectorized failures show ingestion wording and sanitize details', () => {
  const source = readFileSync(new URL('../components/notebook/SourcesPanel.tsx', import.meta.url), 'utf8');
  const unvectorized = source.slice(source.indexOf('expandedUnvectorized &&'));
  assert.notEqual(unvectorized, '', 'unvectorized section not found');
  assert.match(unvectorized, /入库失败/);
  assert.match(unvectorized, /sanitizeUserMessageText/);
});

test('AC-ERR-07 audio preview failures sanitize error_msg before throwing', () => {
  const source = readFileSync(new URL('../stores/useNotebookStore.ts', import.meta.url), 'utf8');
  const failedBranch = source.slice(source.indexOf("data.status === 'failed'"), source.indexOf("data.status === 'confirmed'"));
  assert.match(failedBranch, /sanitizeUserMessageText\(data\.error_msg/);
  assert.doesNotMatch(failedBranch, /throw new Error\(data\.error_msg/);
});

test('AC-ERR-07 settings test results do not render raw detail by default', () => {
  const source = readFileSync(new URL('../pages/SettingsPage.tsx', import.meta.url), 'utf8');
  const formatter = source.slice(source.indexOf('const formatTestResultMessage'), source.indexOf('// 获取当前选中 provider'));
  assert.match(formatter, /showDetail: false/);
  assert.doesNotMatch(formatter, /message:\s*result\.detail/);
});

test('AC-ERR-07 preserves 1004 1005 1006 interceptor behavior', () => {
  const source = readFileSync(new URL('../api/client.ts', import.meta.url), 'utf8');
  assert.match(source, /data\.code === 1004/);
  assert.match(source, /data\.code === 1005 \|\| data\.code === 1006/);
  assert.match(source, /doRefreshToken/);
  assert.match(source, /clearAuth\('disabled'\)/);
});

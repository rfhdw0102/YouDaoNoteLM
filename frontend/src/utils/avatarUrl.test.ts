import test from 'node:test';
import assert from 'node:assert/strict';

import { withAvatarCacheBust } from './avatarUrl.ts';

// # T258: relative proxy URLs need a changing key after re-upload.
test('# T258 appends a cache-buster to a relative proxy URL', () => {
  assert.equal(
    withAvatarCacheBust('/api/v1/files/avatar/avatars/1.png', 123),
    '/api/v1/files/avatar/avatars/1.png?v=123',
  );
});

test('# T258 preserves an existing query on a relative proxy URL', () => {
  assert.equal(
    withAvatarCacheBust('/api/v1/files/avatar/avatars/1.png?x=1', 123),
    '/api/v1/files/avatar/avatars/1.png?x=1&v=123',
  );
});

test('# T258 does not alter an absolute MinIO presigned URL', () => {
  const url = 'https://minio.example/avatars/1.png?X-Amz-Signature=abc';
  assert.equal(withAvatarCacheBust(url, 123), url);
});

test('# T258 leaves http absolute URLs and empty strings unchanged', () => {
  const url = 'http://minio.example/avatars/1.png?X-Amz-Signature=abc';
  assert.equal(withAvatarCacheBust(url, 123), url);
  assert.equal(withAvatarCacheBust('', 123), '');
});

test('# T258 does not treat a protocol-relative URL as a proxy URL', () => {
  const url = '//cdn.example/a.png';
  assert.equal(withAvatarCacheBust(url, 123), url);
});

test('# T258 conservatively leaves other strings unchanged', () => {
  assert.equal(withAvatarCacheBust('avatars/1.png', 123), 'avatars/1.png');
});

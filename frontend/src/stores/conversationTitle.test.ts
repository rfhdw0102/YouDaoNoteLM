import test from 'node:test';
import assert from 'node:assert/strict';

import {
  DEFAULT_CONVERSATION_TITLE,
  normalizeConversationTitle,
  isDefaultConversationTitle,
  deriveConversationTitle,
} from './conversationTitle.ts';

test('normalizeConversationTitle falls back to default for empty / default titles', () => {
  assert.equal(normalizeConversationTitle(undefined), DEFAULT_CONVERSATION_TITLE);
  assert.equal(normalizeConversationTitle(''), DEFAULT_CONVERSATION_TITLE);
  assert.equal(normalizeConversationTitle('   '), DEFAULT_CONVERSATION_TITLE);
  assert.equal(normalizeConversationTitle(DEFAULT_CONVERSATION_TITLE), DEFAULT_CONVERSATION_TITLE);
  assert.equal(normalizeConversationTitle(null, ''), '');
});

test('normalizeConversationTitle strips quotes and whitespace', () => {
  assert.equal(normalizeConversationTitle('  "RAG 原理" '), 'RAG 原理');
  assert.equal(normalizeConversationTitle('“检索增强”'), '检索增强');
});

test('isDefaultConversationTitle detects unnamed conversations', () => {
  assert.equal(isDefaultConversationTitle('新对话'), true);
  assert.equal(isDefaultConversationTitle(''), true);
  assert.equal(isDefaultConversationTitle('RAG 原理'), false);
});

test('deriveConversationTitle builds a short title from the first user message', () => {
  assert.equal(deriveConversationTitle('你好'), '你好');
  assert.equal(deriveConversationTitle('\n\n  你好  \n第二行'), '你好');
  assert.equal(deriveConversationTitle('# 什么是 RAG 检索增强生成？请详细讲讲'), '什么是 RAG 检索增强生成？请详细讲讲');
  assert.equal(
    deriveConversationTitle('请详细解释一下检索增强生成和向量数据库之间的关系以及实现细节'),
    '请详细解释一下检索增强生成和向量数据库之…'
  );
  assert.equal(deriveConversationTitle('   '), DEFAULT_CONVERSATION_TITLE);
});

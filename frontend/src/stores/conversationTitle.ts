export const DEFAULT_CONVERSATION_TITLE = '新对话';
const FALLBACK_TITLE_MAX_LENGTH = 20;

/** 规范化会话标题：去空白、去引号；空值或默认标题返回 fallback（默认"新对话"） */
export const normalizeConversationTitle = (
  title?: string | null,
  fallback: string = DEFAULT_CONVERSATION_TITLE
) => {
  const value = (title ?? '').trim().replace(/^["'“”‘’]+|["'“”‘’]+$/g, '').trim();
  if (!value || value === DEFAULT_CONVERSATION_TITLE) return fallback;
  return value;
};

/** 是否仍为未命名（默认）标题 */
export const isDefaultConversationTitle = (title?: string | null) =>
  normalizeConversationTitle(title) === DEFAULT_CONVERSATION_TITLE;

/** 后端标题生成失败时的前端兜底：取用户首条消息生成不超过 20 字的标题 */
export const deriveConversationTitle = (content: string) => {
  const firstLine = content
    .split(/\r?\n/)
    .map((line) => line.replace(/^[#>*\-\s]+/, '').trim())
    .find((line) => line.length > 0) ?? '';
  const chars = Array.from(firstLine);
  const clipped = chars.length > FALLBACK_TITLE_MAX_LENGTH
    ? `${chars.slice(0, FALLBACK_TITLE_MAX_LENGTH).join('')}…`
    : firstLine;
  return normalizeConversationTitle(clipped);
};

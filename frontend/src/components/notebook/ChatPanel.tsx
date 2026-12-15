import { useState, useRef, useEffect, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { motion, AnimatePresence } from 'framer-motion';
import {
  Plus, MessageSquare, Trash2, Loader2,
  ChevronDown, ChevronRight, Sparkles, Edit3, X, Copy, Check,
  Bot, Settings, BookOpen, ArrowLeft
} from 'lucide-react';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { visit } from 'unist-util-visit';
import { useNotebookStore } from '../../stores/useNotebookStore';
import { normalizeConversationTitle } from '../../stores/conversationTitle';
import { cn } from '../../utils/cn';
import { listLLMConfigs } from '../../api/userConfig';
import type { UserLLMConfig } from '../../api/userConfig';
import type { Reference, ChatMessageFeedback } from '../../types';
import type { Root, Text } from 'mdast';
import AnswerFeedbackControls from './AnswerFeedbackControls';
import CitationChip from './CitationChip';
import ResearchComposer from '../ui/ResearchComposer';
import { emitEvidenceEvent } from '../../utils/evidenceBus';

function referenceMatchesSource(ref: Reference, sourceId: string): boolean {
  return String(ref.sourceId) === String(sourceId);
}

/** 稳定 sourceId 缺失时，按来源标题匹配对应行 */
function resolveSourceId(ref: Reference, notebook: { sources: { id: string; name: string }[] } | undefined): string | undefined {
  if (ref.sourceId) {
    const exact = notebook?.sources.find((s) => referenceMatchesSource(ref, s.id));
    if (exact) return exact.id;
  }
  return notebook?.sources.find((s) => s.name === ref.sourceName)?.id;
}

// Reference popover component
function ReferencePopover({ references, startIndex = 1, notebook }: { references: Reference[]; startIndex?: number; notebook?: { sources: { id: string; name: string }[] } }) {
  const [openIndex, setOpenIndex] = useState<number | null>(null);
  const [popoverStyle, setPopoverStyle] = useState<React.CSSProperties>({});
  const popoverRef = useRef<HTMLDivElement>(null);
  const buttonRefs = useRef<(HTMLButtonElement | null)[]>([]);

  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (popoverRef.current && !popoverRef.current.contains(e.target as Node)) {
        setOpenIndex(null);
      }
    }
    document.addEventListener('mousedown', handleClickOutside);
    return () => document.removeEventListener('mousedown', handleClickOutside);
  }, []);

  const handleToggle = (idx: number, e: React.MouseEvent) => {
    e.stopPropagation();
    if (openIndex === idx) {
      setOpenIndex(null);
      return;
    }

    // Calculate position
    const button = buttonRefs.current[idx];
    if (button) {
      const rect = button.getBoundingClientRect();
      const viewportHeight = window.innerHeight;
      const popoverHeight = 200; // approximate height

      // Determine if popover should go above or below
      const spaceAbove = rect.top;
      const spaceBelow = viewportHeight - rect.bottom;

      let top: number;
      const left = rect.left + rect.width / 2;

      if (spaceAbove > popoverHeight || spaceAbove > spaceBelow) {
        // Show above
        top = rect.top - 8;
        setPopoverStyle({
          position: 'fixed',
          top: `${top}px`,
          left: `${left}px`,
          transform: 'translate(-50%, -100%)',
          zIndex: 9999,
        });
      } else {
        // Show below
        top = rect.bottom + 8;
        setPopoverStyle({
          position: 'fixed',
          top: `${top}px`,
          left: `${left}px`,
          transform: 'translateX(-50%)',
          zIndex: 9999,
        });
      }
    }

    setOpenIndex(idx);
  };

  return (
    <span className="inline-flex gap-0.5 text-xs relative align-[1px]">
      {references.map((ref, idx) => {
        const sourceId = resolveSourceId(ref, notebook);
        return (
          <span key={idx}>
            <CitationChip
              index={startIndex + idx}
              sourceId={sourceId}
              title={ref.sourceName}
              onHover={(id) => emitEvidenceEvent({ type: 'hover', sourceId: id })}
              onFocus={(id) => emitEvidenceEvent({ type: 'focus', sourceId: id })}
              onClick={(id) => emitEvidenceEvent({ type: 'locate', sourceId: id })}
            />
            <button
              ref={(el) => { buttonRefs.current[idx] = el; }}
              onClick={(e) => handleToggle(idx, e)}
              className="inline-flex items-center justify-center w-4 h-4 rounded text-[10px] font-bold bg-rd-blue-soft text-rd-blue hover:bg-rd-blue/30 transition-colors cursor-pointer"
              aria-label={`查看引用原文 ${startIndex + idx}`}
              title="查看引用原文"
            >
              ↗
            </button>
          {openIndex === idx && (
            <div
              ref={popoverRef}
              style={popoverStyle}
              className="w-72 bg-rd-sheet border border-rd-line rounded-[14px] shadow-[var(--rd-shadow)] overflow-hidden"
            >
              <div className="flex items-center justify-between px-3 py-2 border-b border-rd-line bg-rd-canvas/50">
                <span className="text-xs font-medium text-rd-blue truncate">{ref.sourceName}</span>
                <button
                  onClick={() => setOpenIndex(null)}
                  className="p-0.5 hover:bg-rd-hover rounded cursor-pointer"
                >
                  <X size={12} className="text-rd-muted" />
                </button>
              </div>
              <div className="px-3 py-2 max-h-48 overflow-y-auto">
                <div className="prose prose-xs prose-invert max-w-none text-xs">
                  <Markdown remarkPlugins={[remarkGfm]}>{ref.chunkContent}</Markdown>
                </div>
              </div>
              <div className="px-3 py-1.5 border-t border-rd-line bg-rd-canvas/30 flex justify-end">
                <button
                  onClick={async (e) => {
                    e.stopPropagation();
                    // 优先使用 Clipboard API（HTTPS 环境）
                    if (navigator.clipboard && window.isSecureContext) {
                      try {
                        await navigator.clipboard.writeText(ref.chunkContent);
                        return;
                      } catch (err) {
                        console.warn('Clipboard API failed, falling back to execCommand:', err);
                      }
                    }
                    // Fallback：使用 textarea + execCommand（兼容 HTTP 环境）
                    try {
                      const textarea = document.createElement('textarea');
                      textarea.value = ref.chunkContent;
                      textarea.style.position = 'fixed';
                      textarea.style.left = '-9999px';
                      textarea.style.top = '-9999px';
                      document.body.appendChild(textarea);
                      textarea.focus();
                      textarea.select();
                      document.execCommand('copy');
                      document.body.removeChild(textarea);
                    } catch (err) {
                      console.error('Failed to copy:', err);
                    }
                  }}
                  className="flex items-center gap-1 text-[10px] text-rd-muted hover:text-rd-blue transition-colors cursor-pointer"
                >
                  <Copy size={10} /> 复制
                </button>
              </div>
            </div>
          )}
          </span>
        );
      })}
    </span>
  );
}

// Remark plugin to extract reference markers [1], [2], etc.
function remarkExtractReferences(references: Reference[]) {
  return (tree: Root) => {
    // eslint-disable-next-line @typescript-eslint/no-explicit-any
    visit(tree, 'text', ((node: Text, index: number | undefined, parent: any) => {
      if (!parent || index === undefined) return;

      const refRegex = /\[(\d+)\]/g;
      const parts: Array<Text | { type: string; data: Record<string, unknown> }> = [];
      let lastIndex = 0;
      let match;

      while ((match = refRegex.exec(node.value)) !== null) {
        const refIdx = parseInt(match[1]) - 1;

        // Add text before the reference
        if (match.index > lastIndex) {
          parts.push({
            type: 'text',
            value: node.value.slice(lastIndex, match.index),
          } as Text);
        }

        // Add reference node if valid
        if (refIdx >= 0 && refIdx < references.length) {
          parts.push({
            type: 'referenceMarker',
            data: {
              hName: 'span',
              hProperties: {
                className: 'ref-marker',
                'data-ref-idx': refIdx,
              },
              hChildren: [{ type: 'text', value: match[0] }],
            },
          });
        } else {
          parts.push({ type: 'text', value: match[0] } as Text);
        }

        lastIndex = match.index + match[0].length;
      }

      // Add remaining text
      if (lastIndex < node.value.length) {
        parts.push({
          type: 'text',
          value: node.value.slice(lastIndex),
        } as Text);
      }

      if (parts.length > 0) {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        parent.children.splice(index, 1, ...parts as any);
        return index + parts.length;
      }
    }) as any);
  };
}

// 去除 LLM 回答末尾自动生成的引用来源列表（如 "参考来源："、"## 参考资料"、"> 引用来源：..." 等）
function stripTrailingReferenceList(content: string): string {
  // 匹配作为"引用列表标题"的行：行首可选 #、>、**，后接关键词，行尾可含 **、:、：
  const headerPattern = /^[ \t]*(?:#{1,6}\s+|>\s*|\*\*)?\s*(?:参考来源|参考资料|引用来源|引用列表|参考文献|引用文献|参考引用|References|Sources|Citations)\b[^\n]*$/gim;
  let lastIdx = -1;
  let m: RegExpExecArray | null;
  while ((m = headerPattern.exec(content)) !== null) {
    lastIdx = m.index;
  }
  // 仅当该标题位于内容后半段时才裁剪，避免误删正文中的"参考"字样
  if (lastIdx >= 0 && lastIdx / content.length > 0.4) {
    return content.slice(0, lastIdx).replace(/\s+$/, '');
  }
  return content;
}

// Custom markdown component with reference support
function MarkdownWithReferences({
  content,
  references,
  notebook,
}: {
  content: string;
  references?: Reference[];
  notebook?: { sources: { id: string; name: string }[] };
}) {
  const displayContent = stripTrailingReferenceList(content);
  if (!displayContent) {
    return null;
  }

  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const remarkPlugins: any[] = references && references.length > 0
    ? [remarkGfm, [remarkExtractReferences, references]]
    : [remarkGfm];

  return (
    <div className="prose prose-sm prose-invert max-w-none select-text">
      <Markdown
        remarkPlugins={remarkPlugins}
        components={{
          span: (props) => {
            const refIdx = (props as Record<string, unknown>)['data-ref-idx'] as string | undefined;
            if (refIdx !== undefined && references) {
              const idx = parseInt(refIdx);
              const ref = references[idx];
              if (ref) {
                return (
                  <ReferencePopover
                    references={[ref]}
                    startIndex={idx + 1}
                    notebook={notebook}
                  />
                );
              }
            }
            return <span {...props} />;
          },
        }}
      >
        {displayContent}
      </Markdown>
    </div>
  );
}

// Copy button component with feedback
function CopyButton({
  content,
  onCopy,
  variant = 'dark'
}: {
  content: string;
  onCopy: (content: string) => Promise<boolean>;
  variant?: 'light' | 'dark';
}) {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    const success = await onCopy(content);
    if (success) {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const baseClasses = variant === 'light'
    ? 'text-white/70 hover:text-white'
    : 'text-rd-muted hover:text-rd-blue';

  return (
    <button
      onClick={handleCopy}
      className={`flex items-center gap-1 text-xs transition-colors cursor-pointer ${baseClasses}`}
    >
      {copied ? (
        <>
          <Check size={11} /> 已复制
        </>
      ) : (
        <>
          <Copy size={11} /> 复制
        </>
      )}
    </button>
  );
}

export interface ChatPanelProps {
  notebookName?: string;
  notebookNameInput?: string;
  setNotebookNameInput?: (name: string) => void;
  editingName?: boolean;
  setEditingName?: (editing: boolean) => void;
  onFinishRename?: () => void;
  sourcesCount?: number;
  onBackHome?: () => void;
}

export default function ChatPanel({
  notebookName = '',
  notebookNameInput = '',
  setNotebookNameInput,
  editingName = false,
  setEditingName,
  onFinishRename,
  sourcesCount = 0,
  onBackHome,
}: ChatPanelProps = {}) {
  const navigate = useNavigate();
  const {
    currentNotebookId, currentConversationId,
    notebooks, streamingContent, createConversation, setCurrentConversation, deleteConversation,
    renameConversation, sendMessage, stopGeneration, fetchMessages, updateMessage
  } = useNotebookStore();

  const notebook = notebooks.find((n) => n.id === currentNotebookId);
  const conversation = notebook?.conversations.find((c) => c.id === currentConversationId);
  const conversationTitle = normalizeConversationTitle(conversation?.title);

  const [input, setInput] = useState('');
  const [showConvList, setShowConvList] = useState(false);
  const [showModelList, setShowModelList] = useState(false);
  const [editingConvId, setEditingConvId] = useState<string | null>(null);
  const [editConvTitle, setEditConvTitle] = useState('');
  const [llmConfigs, setLlmConfigs] = useState<UserLLMConfig[]>([]);
  const [selectedLlmConfigId, setSelectedLlmConfigId] = useState<number>(0);
  const [deletingConvId, setDeletingConvId] = useState<string | null>(null);
  const messagesEndRef = useRef<HTMLDivElement>(null);
  const prevConvIdRef = useRef<string | null>(null);
  const prevStreamingConvIdRef = useRef<string | null>(null);
  const modelListRef = useRef<HTMLDivElement>(null);

  // Check if any message is streaming
  const isStreaming = conversation?.messages.some((m) => m.isStreaming) ?? false;

  // Get the streaming message content for display
  const streamingMessage = conversation?.messages.find((m) => m.isStreaming);
  const displayContent = streamingMessage?.content || streamingContent;

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [conversation?.messages, displayContent]);

  // 当会话切换时，记录需要停止流式生成的旧会话 ID
  useEffect(() => {
    if (currentNotebookId && conversation?.id && conversation.id !== prevConvIdRef.current) {
      const prevConvId = prevConvIdRef.current;
      // 检查旧会话是否有流式消息
      if (prevConvId) {
        const nb = notebooks.find((n) => n.id === currentNotebookId);
        const prevConv = nb?.conversations.find((c) => c.id === prevConvId);
        if (prevConv?.messages.some((m) => m.isStreaming)) {
          prevStreamingConvIdRef.current = prevConvId;
        }
      }
      prevConvIdRef.current = conversation.id;
    }
  }, [currentNotebookId, conversation?.id, notebooks]);

  // 拉取消息：如果有旧会话正在流式生成，等停止完成后再拉取（防止旧流的 onDone 回调覆盖新数据）
  useEffect(() => {
    if (!currentNotebookId || !conversation?.id) return;

    const streamingConvId = prevStreamingConvIdRef.current;
    if (streamingConvId) {
      prevStreamingConvIdRef.current = null;
      console.log('[ChatPanel] 等待停止旧会话流后再拉取消息:', streamingConvId);
      stopGeneration(currentNotebookId, streamingConvId)
        .catch(() => {})
        .finally(() => {
          fetchMessages(currentNotebookId, conversation.id);
        });
    } else {
      fetchMessages(currentNotebookId, conversation.id);
    }
  }, [currentNotebookId, conversation?.id, fetchMessages, stopGeneration]);

  // Load LLM configs on mount
  useEffect(() => {
    listLLMConfigs().then((res) => {
      if (res.code === 0 && res.data) {
        const enabledConfigs = res.data.filter((c) => c.enabled);
        setLlmConfigs(enabledConfigs);
        if (enabledConfigs.length > 0 && selectedLlmConfigId === 0) {
          setSelectedLlmConfigId(enabledConfigs[0].id);
        }
      }
    }).catch((err) => {
      console.error('Failed to load LLM configs:', err);
    });
  }, []);

  // Close model dropdown on outside click
  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (modelListRef.current && !modelListRef.current.contains(e.target as Node)) {
        setShowModelList(false);
      }
    }
    if (showModelList) {
      document.addEventListener('mousedown', handleClickOutside);
      return () => document.removeEventListener('mousedown', handleClickOutside);
    }
  }, [showModelList]);

  const handleCopy = useCallback(async (content: string) => {
    // 优先使用 Clipboard API（HTTPS 环境）
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(content);
        return true;
      } catch (err) {
        console.warn('Clipboard API failed, falling back to execCommand:', err);
      }
    }

    // Fallback：使用 textarea + execCommand（兼容 HTTP 环境）
    try {
      const textarea = document.createElement('textarea');
      textarea.value = content;
      textarea.style.position = 'fixed';
      textarea.style.left = '-9999px';
      textarea.style.top = '-9999px';
      document.body.appendChild(textarea);
      textarea.focus();
      textarea.select();
      const success = document.execCommand('copy');
      document.body.removeChild(textarea);
      return success;
    } catch (err) {
      console.error('Failed to copy:', err);
      return false;
    }
  }, []);

  if (!notebook || !currentNotebookId) return null;

  // 选中且非错误状态的资料都传给后端（未向量化的资料由后端自行处理）
  const selectedSources = notebook.sources.filter((s) => s.selected && s.status !== 'error');

  const handleSend = async () => {
    if (!input.trim() || isStreaming || !conversation?.id) return;
    if (llmConfigs.length === 0) return;

    const messageContent = input.trim();
    setInput('');

    const sourceIds = selectedSources.map((s) => Number(s.id));

    try {
      await sendMessage(currentNotebookId, conversation.id, messageContent, sourceIds, selectedLlmConfigId);
    } catch (err) {
      console.error('Failed to send message:', err);
    }
  };

  const handleStop = async () => {
    if (!conversation?.id || !currentNotebookId) return;
    await stopGeneration(currentNotebookId, conversation.id);
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      handleSend();
    }
  };

  const handleStartRenameConv = (id: string, title: string) => {
    setEditingConvId(id);
    setEditConvTitle(title);
  };

  const handleFinishRenameConv = async () => {
    if (editingConvId && editConvTitle.trim()) {
      try {
        await renameConversation(currentNotebookId, editingConvId, editConvTitle.trim());
      } catch (err) {
        console.error('Failed to rename conversation:', err);
      }
    }
    setEditingConvId(null);
  };

  return (
    <div className="rd h-full flex flex-col bg-rd-sheet text-rd-ink">
      {/* Header：左侧笔记本上下文（返回 + 可重命名名称 + 来源数），右侧对话列表 + 新对话（52px，与左右栏对齐） */}
      <div className="relative flex-shrink-0">
      <div className="h-[52px] flex items-center justify-between gap-3 px-[18px] bg-rd-sheet">
        <div className="flex items-center gap-2 min-w-0">
          <button
            onClick={onBackHome}
            className="p-1.5 -ml-1.5 rounded-lg text-rd-muted hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer flex-shrink-0"
            aria-label="返回首页"
          >
            <ArrowLeft size={16} />
          </button>
          {editingName ? (
            <input
              autoFocus
              value={notebookNameInput}
              onChange={(e) => setNotebookNameInput?.(e.target.value)}
              onBlur={onFinishRename}
              onKeyDown={(e) => {
                if (e.key === 'Enter') onFinishRename?.();
                if (e.key === 'Escape') { setNotebookNameInput?.(notebookName); setEditingName?.(false); }
              }}
              className="min-w-0 w-[140px] text-[13px] font-semibold text-rd-ink bg-transparent outline-none border-b border-rd-blue px-1 py-0.5"
            />
          ) : (
            <button
              onClick={() => setEditingName?.(true)}
              className="group flex items-center gap-1.5 min-w-0 text-[13px] font-semibold text-rd-ink hover:text-rd-blue transition-colors cursor-pointer"
              title="点击重命名"
            >
              <span className="truncate max-w-[180px]">{notebookName || notebook?.name || ''}</span>
              <Edit3 size={12} className="opacity-0 group-hover:opacity-100 text-rd-muted transition-opacity flex-shrink-0" />
            </button>
          )}
          <span className="inline-flex items-center gap-1 h-[22px] px-2 rounded-full bg-rd-blue-soft text-rd-blue text-[11px] flex-shrink-0">
            <BookOpen size={11} /> {sourcesCount} 个来源
          </span>
          {conversation && (
            <span
              className="flex items-center gap-1 min-w-0 text-xs text-rd-muted"
              title={`当前会话：${conversationTitle}`}
              data-testid="current-conversation-title"
            >
              <ChevronRight size={12} className="flex-shrink-0 text-rd-muted/70" />
              <span className="truncate max-w-[200px] text-rd-ink-2 font-medium">{conversationTitle}</span>
            </span>
          )}
        </div>

        <div className="flex items-center gap-2 flex-shrink-0">
          <button
            onClick={() => setShowConvList(!showConvList)}
            className="flex items-center gap-1.5 h-[28px] px-2 rounded-lg text-xs font-medium text-rd-ink-2 hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer"
            aria-label="对话列表"
          >
            <MessageSquare size={13} />
            <ChevronDown size={12} className={cn('transition-transform', showConvList && 'rotate-180')} />
          </button>
          <button
            onClick={async () => {
              try {
                await createConversation(currentNotebookId);
              } catch (err) {
                console.error('Failed to create conversation:', err);
              }
            }}
            className="flex items-center gap-1.5 h-[28px] px-2.5 rounded-lg text-xs font-medium text-rd-blue bg-rd-blue-soft hover:bg-rd-blue/15 transition-colors cursor-pointer flex-shrink-0"
          >
            <Plus size={13} /> 新对话
          </button>
        </div>
      </div>

          {/* Conversation switcher dropdown（从头部下方展开） */}
          <AnimatePresence>
            {showConvList && (
              <>
                <div className="fixed inset-0 z-40" onClick={() => setShowConvList(false)} />
                <motion.div
                  initial={{ opacity: 0, y: -4 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -4 }}
                  className="absolute right-[18px] top-[52px] mt-1 w-72 bg-rd-sheet border border-rd-line rounded-[14px] shadow-[var(--rd-shadow)] z-50 max-h-80 overflow-y-auto"
                >
                  <div className="border-rd-line px-2 py-1">
                    {notebook.conversations.map((conv) => (
                      <div
                        key={conv.id}
                        className={cn(
                          'group flex items-center gap-2 px-3 py-2 rounded-lg cursor-pointer transition-all',
                          conversation?.id === conv.id ? 'bg-rd-blue-soft text-rd-blue' : 'text-rd-ink-2 hover:bg-rd-hover'
                        )}
                        onClick={() => {
                          setCurrentConversation(conv.id);
                          setShowConvList(false);
                        }}
                      >
                        <MessageSquare size={12} className="flex-shrink-0" />
                        {editingConvId === conv.id ? (
                          <input
                            autoFocus
                            value={editConvTitle}
                            onChange={(e) => setEditConvTitle(e.target.value)}
                            onBlur={handleFinishRenameConv}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter') handleFinishRenameConv();
                              if (e.key === 'Escape') setEditingConvId(null);
                            }}
                            onClick={(e) => e.stopPropagation()}
                            className="flex-1 text-xs bg-transparent outline-none border-b border-rd-blue"
                          />
                        ) : (
                          <span className="flex-1 text-xs truncate">{normalizeConversationTitle(conv.title)}</span>
                        )}
                        <button
                          onClick={(e) => {
                            e.stopPropagation();
                            handleStartRenameConv(conv.id, normalizeConversationTitle(conv.title));
                          }}
                          className="opacity-0 group-hover:opacity-100 p-0.5 rounded hover:bg-bg-active transition-all cursor-pointer"
                        >
                          <Edit3 size={11} />
                        </button>
                        <button
                          onClick={async (e) => {
                            e.stopPropagation();
                            setDeletingConvId(conv.id);
                            try {
                              await deleteConversation(currentNotebookId, conv.id);
                            } catch (err) {
                              console.error('Failed to delete conversation:', err);
                            } finally {
                              setDeletingConvId(null);
                            }
                          }}
                          disabled={deletingConvId === conv.id}
                          className="opacity-0 group-hover:opacity-100 p-0.5 rounded hover:bg-rd-danger-soft transition-all cursor-pointer disabled:opacity-50"
                        >
                          {deletingConvId === conv.id ? (
                            <Loader2 size={11} className="animate-spin text-rd-danger" />
                          ) : (
                            <Trash2 size={11} className="text-rd-danger" />
                          )}
                        </button>
                      </div>
                    ))}
                  </div>
                </motion.div>
              </>
            )}
          </AnimatePresence>
      </div>

      {/* Messages */}
      <div className="flex-1 overflow-y-auto px-6 py-5 space-y-5">
        {(!conversation || conversation.messages.length === 0) && (
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            className="flex flex-col items-center justify-center h-full text-center"
          >
            <div className="w-14 h-14 rounded-2xl bg-rd-blue-soft flex items-center justify-center mb-4">
              <Sparkles size={24} className="text-rd-blue" />
            </div>
            <h2 className="font-display text-[19px] font-semibold tracking-[-0.015em] text-rd-ink">
              开始基于资料提问
            </h2>
            <p className="text-xs text-rd-muted max-w-xs mt-1.5 leading-relaxed">
              先添加资料，或直接向已有资料提问；回答会附上引用编号。
            </p>
          </motion.div>
        )}

        {conversation?.messages.map((msg) => (
          <motion.div
            key={msg.id}
            initial={{ opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            className={cn('flex gap-3', msg.role === 'user' ? 'justify-end' : 'justify-start')}
          >
            {msg.role === 'assistant' && (
              <div className="w-7 h-7 rounded-lg bg-rd-blue-soft flex items-center justify-center flex-shrink-0 mt-0.5">
                <Sparkles size={13} className="text-rd-blue" />
              </div>
            )}
            {msg.role === 'user' ? (
              <div className="flex flex-col items-end gap-1.5 max-w-[80%]">
                <div className="rounded-[14px] rounded-br-[4px] px-3.5 py-2.5 text-[13.5px] bg-rd-blue-soft text-rd-ink">
                  <div className="whitespace-pre-wrap leading-relaxed select-text">{msg.content}</div>
                </div>
                <CopyButton content={msg.content} onCopy={handleCopy} variant="dark" />
              </div>
            ) : (
              <div className="group relative max-w-[100%] text-[13.5px] leading-[1.7] text-rd-ink">
                <div className="assistant-label font-display text-[11px] font-semibold text-rd-blue mb-1 flex items-center gap-1.5">
                  <Sparkles size={12} /> YoudaoNoteLM
                </div>
                {/* AI message with loading state */}
                {msg.isStreaming && !msg.content ? (
                  <div className="flex items-center gap-2 py-1">
                    <Loader2 size={14} className="animate-spin text-rd-blue" />
                    <span className="text-sm text-rd-muted">正在思考...</span>
                  </div>
                ) : (
                  <div>
                    <MarkdownWithReferences
                      content={msg.isStreaming ? displayContent : msg.content}
                      references={msg.references}
                      notebook={notebook}
                    />
                    {msg.isStreaming && (
                      <span className="inline-block w-0.5 h-3 bg-rd-blue ml-0.5 animate-pulse" />
                    )}
                  </div>
                )}

                {/* 来源卡：点击回到证据架并定位 */}
                {!msg.isStreaming && !!msg.references?.length && (
                  <div className="flex gap-1.5 flex-wrap mt-2">
                    {msg.references.map((ref, i) => {
                      const id = resolveSourceId(ref, notebook);
                      return (
                        <button
                          key={`${ref.sourceId}-${i}`}
                          onClick={() => emitEvidenceEvent({ type: 'locate', sourceId: id })}
                          className="inline-flex items-center gap-1 border border-rd-line rounded-[7px] bg-rd-sheet px-[7px] py-1 text-[10.5px] text-rd-ink-2 hover:border-rd-blue hover:text-rd-blue transition-colors cursor-pointer"
                        >
                          <BookOpen size={11} /> {ref.sourceName}{ref.parentBlockId ? ` · p.${ref.parentBlockId}` : ''}
                        </button>
                      );
                    })}
                  </div>
                )}

                {!msg.isStreaming && (
                  <div className="flex items-center gap-2 mt-2">
                    <CopyButton content={msg.content} onCopy={handleCopy} variant="dark" />
                    {/* Feedback controls: only for persisted assistant messages with numeric ID */}
                    {msg.role === 'assistant' && /^\d+$/.test(msg.id) && currentNotebookId && currentConversationId && (
                      <AnswerFeedbackControls
                        messageId={Number(msg.id)}
                        feedback={msg.feedback}
                        onFeedbackChange={(fb: ChatMessageFeedback | null) => {
                          updateMessage(currentNotebookId, currentConversationId, msg.id, { feedback: fb });
                        }}
                      />
                    )}
                  </div>
                )}
              </div>
            )}
            {msg.role === 'user' && (
              <div className="w-7 h-7 rounded-lg bg-rd-blue-soft flex items-center justify-center flex-shrink-0 mt-0.5">
                <span className="text-xs font-bold text-rd-blue">我</span>
              </div>
            )}
          </motion.div>
        ))}

        <div ref={messagesEndRef} />
      </div>

      {/* Input area */}
      <div className="px-[18px] pb-4 flex-shrink-0">
        <ResearchComposer
          compact
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder={isStreaming ? 'AI 正在生成中...' : '输入问题…'}
          rows={2}
          disabled={isStreaming}
          streaming={isStreaming}
          onSend={handleSend}
          onStop={handleStop}
          scopeLabel={`仅本笔记本 · ${selectedSources.length} 个来源`}
          attachIcon
          attachLabel="添加来源"
          onAttach={() => emitEvidenceEvent({ type: 'locate', sourceId: undefined })}
          sendDisabled={llmConfigs.length === 0}
          sendDisabledReason={llmConfigs.length === 0 ? '未配置模型：请先到设置添加 LLM' : '请输入问题'}
          leading={
            llmConfigs.length > 0 ? (
              <div className="relative" ref={modelListRef}>
                <button
                  onClick={() => !isStreaming && setShowModelList(!showModelList)}
                  disabled={isStreaming}
                  className={cn(
                    'flex items-center gap-1.5 h-[26px] text-[11px] px-2.5 rounded-lg border transition-all cursor-pointer',
                    showModelList
                      ? 'bg-rd-blue-soft border-rd-blue/30 text-rd-blue'
                      : 'bg-rd-hover border-rd-line text-rd-ink-2 hover:border-rd-blue/30 hover:text-rd-blue'
                  )}
                >
                  <Bot size={12} />
                  <span className="max-w-[120px] truncate">
                    {llmConfigs.find((c) => c.id === selectedLlmConfigId)?.name || '选择模型'}
                  </span>
                  <ChevronDown size={11} className={cn('transition-transform', showModelList && 'rotate-180')} />
                </button>

                <AnimatePresence>
                  {showModelList && (
                    <motion.div
                      initial={{ opacity: 0, y: 4 }}
                      animate={{ opacity: 1, y: 0 }}
                      exit={{ opacity: 0, y: 4 }}
                      className="absolute left-0 bottom-full mb-1 w-56 bg-rd-sheet border border-rd-line rounded-xl shadow-[var(--rd-shadow)] z-50 overflow-hidden"
                    >
                      <div className="p-1.5">
                        {llmConfigs.map((config) => (
                          <button
                            key={config.id}
                            onClick={() => {
                              setSelectedLlmConfigId(config.id);
                              setShowModelList(false);
                            }}
                            className={cn(
                              'w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-xs transition-all cursor-pointer',
                              config.id === selectedLlmConfigId
                                ? 'bg-rd-blue-soft text-rd-blue'
                                : 'text-rd-ink-2 hover:bg-rd-hover'
                            )}
                          >
                            <div className={cn(
                              'w-6 h-6 rounded-md flex items-center justify-center flex-shrink-0',
                              config.id === selectedLlmConfigId ? 'bg-rd-blue/20' : 'bg-rd-hover'
                            )}>
                              <Bot size={12} className={config.id === selectedLlmConfigId ? 'text-rd-blue' : 'text-rd-muted'} />
                            </div>
                            <div className="flex-1 text-left min-w-0">
                              <div className="font-medium truncate">{config.name || config.model}</div>
                              <div className="text-[10px] text-rd-muted truncate">{config.provider} · {config.model}</div>
                            </div>
                            {config.id === selectedLlmConfigId && (
                              <Check size={12} className="text-rd-blue flex-shrink-0" />
                            )}
                          </button>
                        ))}
                      </div>
                    </motion.div>
                  )}
                </AnimatePresence>
              </div>
            ) : (
              <button
                onClick={() => navigate('/settings')}
                title="未配置模型：请先到设置添加 LLM"
                className="flex items-center gap-1.5 h-[26px] text-[11px] px-2.5 rounded-lg border border-rd-warning/25 bg-rd-warning-soft text-rd-warning hover:border-rd-warning/50 transition-colors cursor-pointer"
              >
                <Settings size={12} />
                未配置模型 · 去设置
              </button>
            )
          }
        />
      </div>
    </div>
  );
}

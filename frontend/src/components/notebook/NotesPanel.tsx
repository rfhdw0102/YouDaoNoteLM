import { useEffect, useRef, useState } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import {
  FileText, Map, HelpCircle, Presentation, Search,
  Trash2, Edit3, Download, ArrowLeft,
  Copy, Eye, Code, BookOpen, Loader2, X, AlertCircle, Globe, ShieldOff,
  SlidersHorizontal, ChevronDown, Sparkles
} from 'lucide-react';
import { useNotebookStore } from '../../stores/useNotebookStore';
import { cn } from '../../utils/cn';
import type { Note, NoteType } from '../../types';
import { exportGenerationFile, downloadBlob } from '../../api/generation';
import MindmapViewer from './MindmapViewer';
import QuizCard from './QuizCard';
import PPTViewer from './PPTViewer';
import Button from '../ui/Button';
import StudioTaskCard from './StudioTaskCard';
import StudioResultCard from './StudioResultCard';

const typeIcons: Record<NoteType, typeof FileText> = {
  note: FileText,
  mindmap: Map,
  quiz: HelpCircle,
  ppt: Presentation,
};

const typeLabels: Record<NoteType, string> = {
  note: '笔记',
  mindmap: '思维导图',
  quiz: '测验',
  ppt: 'PPT',
};

const typeColors: Record<NoteType, string> = {
  note: 'bg-blue-500/10 text-blue-400',
  mindmap: 'bg-teal/10 text-teal',
  quiz: 'bg-orange-500/10 text-orange-400',
  ppt: 'bg-purple-500/10 text-purple-400',
};

/** Studio 分段 Tab：[类型, Tab 文案, 生成按钮文案, 空态前两字, 图标] */
const STUDIO_TABS: [NoteType, string, string, string, typeof FileText][] = [
  ['note', '笔记', '生成笔记', '笔记', FileText],
  ['mindmap', '导图', '生成导图', '导图', Map],
  ['ppt', '演示', '生成演示', '演示', Presentation],
  ['quiz', '测验', '生成测验', '测验', HelpCircle],
];

export default function NotesPanel() {
  const { currentNotebookId, getCurrentNotebook, deleteNote, renameNote, toggleNoteSource, generateNote, generationTasks, generationError, clearGenerationError, connectGenerationTasks, disconnectGenerationTasks, deleteGenerationTask } = useNotebookStore();
  const notebook = getCurrentNotebook();

  const [searchQuery, setSearchQuery] = useState('');
  const [selectedNote, setSelectedNote] = useState<Note | null>(null);
  const [viewMode, setViewMode] = useState<'visual' | 'source'>('visual');
  const [contextMenuId, setContextMenuId] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editTitle, setEditTitle] = useState('');
  const [genPrompt, setGenPrompt] = useState('');
  const [useWeb, setUseWeb] = useState(true);
  const [allowDegrade, setAllowDegrade] = useState(true);
  const [pptStyle, setPptStyle] = useState<string>('auto');
  const [studioTab, setStudioTab] = useState<NoteType>('note');
  const [showOptions, setShowOptions] = useState(false);
  const optionsBtnRef = useRef<HTMLButtonElement>(null);
  const optionsPopRef = useRef<HTMLDivElement>(null);

  // 选项浮层：点外部 / Esc 关闭，Esc 把焦点还给「选项」按钮
  useEffect(() => {
    if (!showOptions) return;
    const onMouseDown = (e: MouseEvent) => {
      const target = e.target as Node;
      if (optionsPopRef.current?.contains(target) || optionsBtnRef.current?.contains(target)) return;
      setShowOptions(false);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      setShowOptions(false);
      optionsBtnRef.current?.focus();
    };
    document.addEventListener('mousedown', onMouseDown);
    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onMouseDown);
      document.removeEventListener('keydown', onKeyDown);
    };
  }, [showOptions]);

  useEffect(() => {
    if (!currentNotebookId) return;
    connectGenerationTasks(currentNotebookId);
    return () => disconnectGenerationTasks();
  }, [currentNotebookId, connectGenerationTasks, disconnectGenerationTasks]);

  if (!notebook || !currentNotebookId) return null;

  const filteredNotes = notebook.notes.filter((n) =>
    n.type === studioTab && n.title.toLowerCase().includes(searchQuery.toLowerCase())
  );
  const studioTasks = generationTasks
    .filter((task) => task.notebookId === currentNotebookId)
    .sort((a, b) => (b.updatedAt ?? 0) - (a.updatedAt ?? 0))
    .slice(0, 4);
  const activeGenerationTasks = generationTasks
    .filter((task) => task.notebookId === currentNotebookId && (task.status === 'pending' || task.status === 'running'))
    .sort((a, b) => {
      if ((a.sequence ?? 0) !== (b.sequence ?? 0)) return (a.sequence ?? 0) - (b.sequence ?? 0);
      if (a.createdAt !== b.createdAt) return a.createdAt - b.createdAt;
      return a.taskId.localeCompare(b.taskId);
    });

  const handleStartRename = (id: string, title: string) => {
    setEditingId(id);
    setEditTitle(title);
    setContextMenuId(null);
  };

  const handleFinishRename = () => {
    if (editingId && editTitle.trim()) {
      renameNote(currentNotebookId, editingId, editTitle.trim());
    }
    setEditingId(null);
  };

  const handleCopy = (content: string) => {
    // 优先使用 Clipboard API（HTTPS 环境）
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(content).catch(() => {
        // Fallback
        const textarea = document.createElement('textarea');
        textarea.value = content;
        textarea.style.position = 'fixed';
        textarea.style.left = '-9999px';
        textarea.style.top = '-9999px';
        document.body.appendChild(textarea);
        textarea.focus();
        textarea.select();
        document.execCommand('copy');
        document.body.removeChild(textarea);
      });
      return;
    }
    // Fallback：使用 textarea + execCommand（兼容 HTTP 环境）
    const textarea = document.createElement('textarea');
    textarea.value = content;
    textarea.style.position = 'fixed';
    textarea.style.left = '-9999px';
    textarea.style.top = '-9999px';
    document.body.appendChild(textarea);
    textarea.focus();
    textarea.select();
    document.execCommand('copy');
    document.body.removeChild(textarea);
  };

  const handleDownload = async (note: Note) => {
    // PPT 类型调用后端导出 API 生成真正的 .pptx 文件
    if (note.type === 'ppt') {
      try {
        const file = await exportGenerationFile({
          type: note.type,
          content: note.content,
          title: note.title,
        });
        downloadBlob(file.blob, file.filename);
      } catch (err) {
        console.error('PPT export failed:', err);
      }
      return;
    }
    const blob = new Blob([note.content], { type: 'text/markdown' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${note.title}.md`;
    a.click();
    URL.revokeObjectURL(url);
  };

  // 调用后端生成 Agent
  const handleGenerate = (type: NoteType) => {
    if (!currentNotebookId) return;
    void generateNote(currentNotebookId, type, {
      prompt: genPrompt.trim() || undefined,
      useWeb,
      allowDegrade,
      pptStyle: type === 'ppt' ? pptStyle : undefined,
    });
  };

  const getActiveTaskForType = (type: NoteType) =>
    activeGenerationTasks.find((task) => task.type === type);

  const activeTabTask = getActiveTaskForType(studioTab);
  const activeTabMeta = STUDIO_TABS.find(([type]) => type === studioTab) ?? STUDIO_TABS[0];
  const generateLabel = activeTabTask?.status === 'pending'
    ? '排队中'
    : activeTabTask?.status === 'running'
      ? '执行中'
      : activeTabMeta[2];

  // ---- Note Viewer ----
  if (selectedNote) {
    return (
      <div className="h-full flex flex-col bg-rd-sheet">
        <div className="flex items-center justify-between px-3 py-2.5 border-b border-rd-line flex-shrink-0">
          <div className="flex items-center gap-2 min-w-0">
            <button onClick={() => setSelectedNote(null)} className="p-1 rounded-lg text-rd-muted hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer flex-shrink-0">
              <ArrowLeft size={16} />
            </button>
            <div className={cn('p-1.5 rounded-md', typeColors[selectedNote.type])}>
              {(() => { const Icon = typeIcons[selectedNote.type]; return <Icon size={13} />; })()}
            </div>
            <span className="text-sm font-medium text-rd-ink truncate max-w-[200px]">{selectedNote.title}</span>
          </div>
          <div className="flex items-center gap-1">
            {(selectedNote.type === 'mindmap' || selectedNote.type === 'note') && (
              <div className="flex items-center bg-rd-canvas rounded-md p-0.5 mr-1">
                <button onClick={() => setViewMode('visual')} className={cn('px-2 py-1 rounded text-xs transition-colors cursor-pointer', viewMode === 'visual' ? 'bg-rd-blue text-white' : 'text-rd-muted hover:text-rd-ink')}>
                  <Eye size={11} className="inline mr-1" />可视化
                </button>
                <button onClick={() => setViewMode('source')} className={cn('px-2 py-1 rounded text-xs transition-colors cursor-pointer', viewMode === 'source' ? 'bg-rd-blue text-white' : 'text-rd-muted hover:text-rd-ink')}>
                  <Code size={11} className="inline mr-1" />源码
                </button>
              </div>
            )}
            <Button variant="ghost" size="sm" onClick={() => handleCopy(selectedNote.content)}><Copy size={12} /></Button>
            <Button variant="ghost" size="sm" onClick={() => handleDownload(selectedNote)}><Download size={12} /></Button>
          </div>
        </div>

        <div className="flex-1 overflow-auto">
          {selectedNote.type === 'mindmap' && viewMode === 'visual' && <MindmapViewer content={selectedNote.content} />}
          {selectedNote.type === 'quiz' && <QuizCard content={selectedNote.content} />}
          {selectedNote.type === 'ppt' && <PPTViewer content={selectedNote.content} />}
          {selectedNote.type === 'note' && viewMode === 'visual' && (
            <div className="p-6">
              <div className="bg-rd-sheet rounded-xl border border-rd-line p-6 prose prose-sm max-w-none">
                <ReactMarkdown remarkPlugins={[remarkGfm]}>{selectedNote.content}</ReactMarkdown>
              </div>
            </div>
          )}
          {(() => {
            const showSource = selectedNote.type !== 'ppt' && selectedNote.type !== 'quiz' && viewMode === 'source';
            return showSource ? (
              <div className="p-6">
                <div className="bg-rd-sheet rounded-xl border border-rd-line p-6">
                  <pre className="whitespace-pre-wrap text-sm text-rd-ink-2 leading-relaxed font-[family-name:var(--font-mono)]">{selectedNote.content}</pre>
                </div>
              </div>
            ) : null;
          })()}
        </div>
      </div>
    );
  }

  // ---- Main: Studio 生成坞（52px 头部 + 分段 Tab + 单生成按钮/选项浮层 + 常驻搜索 + 结果列表） ----
  return (
    <div className="rd h-full flex flex-col bg-rd-sheet text-rd-ink">
      {/* Studio header（52px，与左/中栏对齐） */}
      <div className="h-[52px] flex items-center px-4 border-b border-rd-line flex-shrink-0 bg-rd-rail">
        <div className="flex items-center gap-2">
          <h3 className="text-[11.5px] font-semibold tracking-[0.06em] text-rd-muted uppercase">Studio</h3>
          <span className="text-[10.5px] text-rd-muted pl-2 border-l border-rd-line">生成坞</span>
        </div>
      </div>

      {/* 4 类分段 Tab：只切换类型与生成按钮文案，四类生成能力都保留 */}
      <div role="tablist" aria-label="生成类型" className="mx-3 mt-3 mb-3 flex gap-0.5 p-[3px] bg-rd-sheet border border-rd-line rounded-[10px] flex-shrink-0">
        {STUDIO_TABS.map(([type, label, , , Icon]) => (
          <button
            key={type}
            type="button"
            role="tab"
            aria-selected={studioTab === type}
            onClick={() => setStudioTab(type)}
            className={cn(
              'flex-1 h-[30px] rounded-[7px] text-[11px] flex items-center justify-center gap-1 cursor-pointer transition-colors',
              studioTab === type
                ? 'bg-rd-blue-soft text-rd-blue font-semibold'
                : 'text-rd-muted hover:text-rd-ink'
            )}
          >
            <Icon size={13} /> {label}
          </button>
        ))}
      </div>

      {/* 操作行：单个生成按钮 + 选项浮层 */}
      <div className="px-3 pb-2.5 flex items-center gap-2 flex-shrink-0 relative">
        <button
          type="button"
          onClick={() => handleGenerate(studioTab)}
          disabled={Boolean(activeTabTask)}
          className={cn(
            'flex-1 h-9 rounded-[10px] text-[12.5px] font-semibold flex items-center justify-center gap-1.5 transition-colors cursor-pointer disabled:cursor-default',
            activeTabTask
              ? 'bg-rd-blue-soft text-rd-blue'
              : 'bg-rd-blue text-white hover:bg-rd-blue-dark'
          )}
        >
          {activeTabTask ? <Loader2 size={14} className="animate-spin" /> : <Sparkles size={14} />}
          {generateLabel}
        </button>
        <button
          ref={optionsBtnRef}
          type="button"
          onClick={() => setShowOptions((v) => !v)}
          aria-expanded={showOptions}
          aria-haspopup="dialog"
          className={cn(
            'h-9 px-2.5 rounded-[10px] border text-[11.5px] flex items-center gap-1.5 transition-colors cursor-pointer',
            showOptions
              ? 'bg-rd-blue-soft border-rd-blue/30 text-rd-blue'
              : 'bg-rd-sheet border-rd-line text-rd-ink-2 hover:border-rd-blue/30 hover:text-rd-blue'
          )}
        >
          <SlidersHorizontal size={13} />
          选项
          <ChevronDown size={11} className={cn('transition-transform', showOptions && 'rotate-180')} />
        </button>

        <AnimatePresence>
          {showOptions && (
            <motion.div
              ref={optionsPopRef}
              role="dialog"
              aria-label="生成选项"
              initial={{ opacity: 0, y: -4 }}
              animate={{ opacity: 1, y: 0 }}
              exit={{ opacity: 0, y: -4 }}
              className="absolute right-3 top-full -mt-1.5 w-[270px] bg-rd-sheet border border-rd-line rounded-[14px] shadow-[0_16px_40px_rgba(19,23,34,0.18)] p-3 z-30"
            >
              <label htmlFor="studio-gen-prompt" className="block text-[10.5px] text-rd-muted mb-1">自定义提示词</label>
              <div className="relative">
                <input
                  id="studio-gen-prompt"
                  type="text"
                  value={genPrompt}
                  onChange={(e) => setGenPrompt(e.target.value)}
                  placeholder="如「聚焦第三章核心概念」"
                  className="w-full h-[30px] px-2 pr-7 rounded-lg border border-rd-line bg-rd-canvas text-[11px] text-rd-ink placeholder:text-rd-muted outline-none focus:border-rd-blue"
                />
                {genPrompt && (
                  <button
                    type="button"
                    onClick={() => setGenPrompt('')}
                    aria-label="清空提示词"
                    className="absolute right-2 top-1/2 -translate-y-1/2 p-0.5 rounded text-rd-muted hover:text-rd-ink cursor-pointer"
                  >
                    <X size={11} />
                  </button>
                )}
              </div>

              <label htmlFor="studio-ppt-style" className="block text-[10.5px] text-rd-muted mt-2.5 mb-1">PPT 风格</label>
              <select
                id="studio-ppt-style"
                value={pptStyle}
                onChange={(e) => setPptStyle(e.target.value)}
                className="w-full h-[30px] px-2 rounded-lg border border-rd-line bg-rd-canvas text-[11px] text-rd-ink outline-none focus:border-rd-blue"
              >
                <option value="auto">自动</option>
                <option value="minimal">简约商务</option>
                <option value="academic">学术清新</option>
                <option value="tech">科技深色</option>
                <option value="warm">暖色叙事</option>
              </select>

              <div className="mt-1.5 flex items-center justify-between gap-2 py-1.5 text-[11.5px] text-rd-ink-2">
                <span className="flex items-center gap-1.5"><Globe size={12} className="text-rd-muted" /> 联网搜索</span>
                <button
                  type="button"
                  role="switch"
                  aria-checked={useWeb}
                  aria-label="联网搜索"
                  onClick={() => setUseWeb(!useWeb)}
                  className={cn(
                    'w-[34px] h-5 rounded-full relative flex-shrink-0 transition-colors cursor-pointer',
                    useWeb ? 'bg-rd-blue' : 'bg-rd-line-strong'
                  )}
                >
                  <span className={cn(
                    'absolute top-0.5 w-4 h-4 rounded-full bg-white shadow-sm transition-all',
                    useWeb ? 'right-0.5' : 'left-0.5'
                  )} />
                </button>
              </div>

              <div className="flex items-center justify-between gap-2 py-1.5 text-[11.5px] text-rd-ink-2">
                <span className="flex items-center gap-1.5"><ShieldOff size={12} className="text-rd-muted" /> 允许降级</span>
                <button
                  type="button"
                  role="switch"
                  aria-checked={allowDegrade}
                  aria-label="允许降级"
                  onClick={() => setAllowDegrade(!allowDegrade)}
                  className={cn(
                    'w-[34px] h-5 rounded-full relative flex-shrink-0 transition-colors cursor-pointer',
                    allowDegrade ? 'bg-rd-blue' : 'bg-rd-line-strong'
                  )}
                >
                  <span className={cn(
                    'absolute top-0.5 w-4 h-4 rounded-full bg-white shadow-sm transition-all',
                    allowDegrade ? 'right-0.5' : 'left-0.5'
                  )} />
                </button>
              </div>
            </motion.div>
          )}
        </AnimatePresence>
      </div>

      {/* 常驻紧凑搜索框（30px）：任何状态都可用，只过滤当前 Tab 的笔记 */}
      <div className="px-3 pb-2.5 flex-shrink-0">
        <div className="relative">
          <Search size={13} className="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-rd-muted" />
          <input
            type="text"
            placeholder="搜索笔记…"
            aria-label="搜索笔记"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="w-full h-[30px] pl-8 pr-8 rounded-lg bg-rd-canvas border border-rd-line text-[11px] text-rd-ink placeholder:text-rd-muted focus:border-rd-blue focus:outline-none"
          />
          {searchQuery && (
            <button
              type="button"
              onClick={() => setSearchQuery('')}
              aria-label="清空搜索"
              className="absolute right-2 top-1/2 -translate-y-1/2 p-0.5 rounded text-rd-muted hover:text-rd-ink cursor-pointer"
            >
              <X size={11} />
            </button>
          )}
        </div>
      </div>

      {/* 错误提示（原位，不丢已输入的选项） */}
      <AnimatePresence>
        {generationError && (
          <motion.div
            initial={{ opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            exit={{ opacity: 0, height: 0 }}
            className="overflow-hidden flex-shrink-0"
          >
            <div className="mx-3 mb-2.5 flex items-start gap-2 rounded-lg border border-rd-danger/25 bg-rd-danger-soft px-3 py-2 text-xs text-rd-danger">
              <AlertCircle size={14} className="flex-shrink-0 mt-px" />
              <span className="flex-1 leading-relaxed">{generationError}</span>
              <button
                onClick={clearGenerationError}
                aria-label="关闭错误提示"
                className="flex-shrink-0 p-0.5 rounded hover:bg-rd-danger/15 transition-colors cursor-pointer text-rd-danger/60 hover:text-rd-danger"
              >
                <X size={12} />
              </button>
            </div>
          </motion.div>
        )}
      </AnimatePresence>

      {/* 生成任务（五态 + 进度：排队 / 执行中，失败与取消在任务卡内重试） */}
      {studioTasks.filter((task) => task.status !== 'completed').length > 0 && (
        <div className="px-3 pb-2.5 flex-shrink-0 space-y-1.5">
          <div className="flex items-center justify-between text-[10.5px] text-rd-muted">
            <span>生成任务</span>
            <span>{studioTasks.filter((t) => t.status === 'pending' || t.status === 'running').length} 个进行中</span>
          </div>
          {studioTasks.filter((task) => task.status !== 'completed').map((task, index) => (
            <StudioTaskCard
              key={task.taskId}
              title={typeLabels[task.type]}
              state={task.status}
              stage={task.status === 'pending' ? '排队等待中…' : task.status === 'running' ? '正在整理资料与生成内容…' : undefined}
              error={task.error}
              index={index + 1}
              onCancel={() => void deleteGenerationTask(task.taskId)}
              onRetry={() => handleGenerate(task.type)}
            />
          ))}
        </div>
      )}

      {/* 最近生成 + 数量（显示当前 Tab 的笔记数） */}
      <div className="h-9 flex items-center justify-between px-4 border-t border-rd-line text-[11px] text-rd-muted font-medium flex-shrink-0">
        <span>最近生成</span>
        <span className="font-mono text-[10px] text-rd-muted bg-rd-hover rounded-full px-1.5 py-px">{filteredNotes.length}</span>
      </div>

      {/* Notes / results list */}
      <div className="flex-1 overflow-y-auto px-2 py-1">
        <AnimatePresence mode="popLayout">
          {filteredNotes.map((note) => {
            const Icon = typeIcons[note.type];
            return (
              <StudioResultCard
                key={note.id}
                title={note.title}
                type={note.type}
                icon={Icon}
                updatedAt={note.updatedAt}
                isSource={note.isSource}
                onOpen={() => setSelectedNote(note)}
                onExport={() => void handleDownload(note)}
                editing={editingId === note.id}
                editValue={editTitle}
                onEditChange={setEditTitle}
                onEditFinish={handleFinishRename}
                onMenu={(e) => { e.stopPropagation(); setContextMenuId(contextMenuId === note.id ? null : note.id); }}
                menu={contextMenuId === note.id ? (
                  <>
                    <div className="fixed inset-0 z-40" onClick={() => setContextMenuId(null)} />
                    <div className="absolute right-2 top-full mt-1 w-40 bg-rd-sheet border border-rd-line rounded-[10px] shadow-[var(--rd-shadow)] z-50 py-1">
                      <button onClick={(e) => { e.stopPropagation(); handleStartRename(note.id, note.title); }} className="w-full flex items-center gap-2 px-3 py-1.5 text-xs text-rd-ink-2 hover:bg-rd-hover cursor-pointer">
                        <Edit3 size={11} /> 重命名
                      </button>
                      <button onClick={(e) => { e.stopPropagation(); toggleNoteSource(currentNotebookId, note.id); setContextMenuId(null); }} className="w-full flex items-center gap-2 px-3 py-1.5 text-xs text-rd-ink-2 hover:bg-rd-hover cursor-pointer">
                        <BookOpen size={11} /> {note.isSource ? '取消来源' : '设为来源'}
                      </button>
                      <button onClick={(e) => { e.stopPropagation(); handleDownload(note); setContextMenuId(null); }} className="w-full flex items-center gap-2 px-3 py-1.5 text-xs text-rd-ink-2 hover:bg-rd-hover cursor-pointer">
                        <Download size={11} /> {note.type === 'ppt' ? '下载 .pptx' : '下载 .md'}
                      </button>
                      <div className="border-t border-rd-line mt-1 pt-1">
                        <button onClick={(e) => { e.stopPropagation(); deleteNote(currentNotebookId, note.id); setContextMenuId(null); }} className="w-full flex items-center gap-2 px-3 py-1.5 text-xs text-rd-danger hover:bg-rd-danger-soft cursor-pointer">
                          <Trash2 size={11} /> 删除
                        </button>
                      </div>
                    </div>
                  </>
                ) : null}
              />
            );
          })}
        </AnimatePresence>

        {filteredNotes.length === 0 && (
          <div className="flex flex-col items-center justify-center py-12 px-4 text-center text-rd-muted">
            <FileText size={30} className="mb-2.5 opacity-30" />
            {searchQuery.trim() ? (
              <>
                <p className="text-[12.5px] font-semibold text-rd-ink-2">没有匹配的{activeTabMeta[3]}</p>
                <p className="text-[11px] mt-1 leading-[1.7]">试试换个关键词。</p>
                <button
                  type="button"
                  onClick={() => setSearchQuery('')}
                  className="mt-2.5 text-[11.5px] font-medium text-rd-blue hover:underline cursor-pointer"
                >
                  清除搜索
                </button>
              </>
            ) : (
              <>
                <p className="text-[12.5px] font-semibold text-rd-ink-2">还没有{activeTabMeta[3]}</p>
                <p className="text-[11px] mt-1 leading-[1.7]">选好类型后点「{activeTabMeta[2]}」。</p>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

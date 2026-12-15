import { useEffect, useState } from 'react';
import { motion, AnimatePresence } from 'framer-motion';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import {
  FileText, Map, HelpCircle, Presentation, Search,
  Trash2, Edit3, Download, ArrowLeft,
  Copy, Eye, Code, BookOpen, Loader2, X, AlertCircle, Globe, ShieldOff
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

  const getGenerationButtonLabel = (type: NoteType) => {
    const task = getActiveTaskForType(type);
    if (task?.status === 'pending') return '排队中';
    if (task?.status === 'running') return '执行中';
    return null;
  };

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

  // ---- Main: Generation buttons + Notes list ----
  return (
    <div className="rd h-full flex flex-col bg-rd-sheet text-rd-ink">
      {/* Studio header + tabs */}
      <div className="px-3 pt-3 pb-2 border-b border-rd-line flex-shrink-0 bg-rd-rail">
        <div className="flex items-center gap-2 mb-2">
          <h3 className="text-[11px] font-semibold tracking-[0.04em] text-rd-muted uppercase">Studio</h3>
          <span className="font-mono text-[10px] text-rd-muted bg-rd-hover rounded-full px-1.5 py-px">生成坞</span>
        </div>
        <div className="flex gap-0.5 p-[3px] bg-rd-rail border border-rd-line rounded-[9px]">
          {([
            ['note', '笔记', FileText], ['mindmap', '导图', Map], ['ppt', '演示', Presentation], ['quiz', '测验', HelpCircle],
          ] as [NoteType, string, typeof FileText][]).map(([type, label, Icon]) => (
            <button
              key={type}
              onClick={() => setStudioTab(type)}
              className={cn(
                'flex-1 h-7 rounded-[7px] text-[10.5px] flex items-center justify-center gap-1 cursor-pointer transition-colors',
                studioTab === type ? 'bg-rd-sheet text-rd-blue font-semibold shadow-[0_1px_4px_rgba(19,23,34,0.09)]' : 'text-rd-muted hover:text-rd-ink'
              )}
            >
              <Icon size={12} /> {label}
            </button>
          ))}
        </div>
      </div>

      {/* Generation controls */}
      <div className="px-3 pt-3 pb-2.5 border-b border-rd-line flex-shrink-0">
        {/* 错误提示 */}
        <AnimatePresence>
          {generationError && (
            <motion.div
              initial={{ opacity: 0, height: 0 }}
              animate={{ opacity: 1, height: 'auto' }}
              exit={{ opacity: 0, height: 0 }}
              className="overflow-hidden"
            >
              <div className="mb-2.5 flex items-start gap-2 rounded-lg border border-rd-danger/25 bg-rd-danger-soft px-3 py-2 text-xs text-rd-danger">
                <AlertCircle size={14} className="flex-shrink-0 mt-px" />
                <span className="flex-1 leading-relaxed">{generationError}</span>
                <button
                  onClick={clearGenerationError}
                  className="flex-shrink-0 p-0.5 rounded hover:bg-rd-danger/15 transition-colors cursor-pointer text-rd-danger/60 hover:text-rd-danger"
                >
                  <X size={12} />
                </button>
              </div>
            </motion.div>
          )}
        </AnimatePresence>

        <div className="grid grid-cols-2 gap-2">
          {[
            { icon: Map, label: '思维导图', type: 'mindmap' as NoteType, color: 'from-teal/20 to-emerald-400/20 text-teal' },
            { icon: Presentation, label: 'PPT', type: 'ppt' as NoteType, color: 'from-purple-500/20 to-pink-400/20 text-purple-400' },
            { icon: HelpCircle, label: '测验', type: 'quiz' as NoteType, color: 'from-orange-400/20 to-amber-400/20 text-orange-400' },
            { icon: FileText, label: '笔记', type: 'note' as NoteType, color: 'from-blue-400/20 to-cyan-400/20 text-blue-400' },
          ].map(({ icon: Icon, label, type, color }) => {
            const activeTask = getActiveTaskForType(type);
            const taskLabel = getGenerationButtonLabel(type);
            return (
              <button
                key={type}
                onClick={() => handleGenerate(type)}
                className={cn(
                  'flex items-center gap-2 p-2.5 rounded-[10px] border transition-colors group cursor-pointer text-left',
                  activeTask
                    ? 'border-rd-blue/40 bg-rd-blue-soft'
                    : 'border-rd-line hover:border-rd-blue/40 hover:bg-rd-blue-soft/40'
                )}
              >
                <div className={cn('w-8 h-8 rounded-lg bg-gradient-to-br flex items-center justify-center flex-shrink-0', color)}>
                  {activeTask ? <Loader2 size={15} className="animate-spin" /> : <Icon size={15} />}
                </div>
                <span className="min-w-0">
                  <span className={cn(
                    'block text-[11.5px] transition-colors',
                    activeTask ? 'text-rd-blue font-medium' : 'text-rd-ink-2 group-hover:text-rd-ink'
                  )}>
                    {label}
                  </span>
                  {taskLabel && (
                    <span className="block text-[10px] text-rd-blue font-medium transition-colors">
                      {taskLabel}
                    </span>
                  )}
                </span>
              </button>
            );
          })}
        </div>

        {/* 自定义提示词 + 选项开关 */}
        <div className="mt-2.5 space-y-2">
          <div className="relative">
            <input
              type="text"
              value={genPrompt}
              onChange={(e) => setGenPrompt(e.target.value)}
              placeholder={'输入自定义提示词，如「聚焦第三章核心概念」...'}
              className={cn(
                'w-full h-8 px-3 pr-8 rounded-lg border text-xs outline-none transition-colors',
                'bg-rd-canvas border-rd-line text-rd-ink placeholder:text-rd-muted',
                'focus:border-rd-blue/50 focus:bg-rd-sheet'
              )}
            />
            {genPrompt && (
              <button
                onClick={() => setGenPrompt('')}
                className="absolute right-2 top-1/2 -translate-y-1/2 p-0.5 rounded text-rd-muted hover:text-rd-ink cursor-pointer"
              >
                <X size={12} />
              </button>
            )}
          </div>

          <div className="flex items-center gap-2 flex-wrap">
            <select
              value={pptStyle}
              onChange={(e) => setPptStyle(e.target.value)}
              title="PPT 风格"
              className={cn(
                'h-7 px-2 rounded-md text-[11px] border outline-none transition-all',
                'bg-rd-canvas border-rd-line text-rd-ink-2 focus:border-rd-blue/40'
              )}
            >
              <option value="auto">PPT风格：自动</option>
              <option value="minimal">简约商务</option>
              <option value="academic">学术清新</option>
              <option value="tech">科技深色</option>
              <option value="warm">暖色叙事</option>
            </select>
            <button
              onClick={() => setUseWeb(!useWeb)}
              className={cn(
                'flex items-center gap-1.5 px-2 py-1 rounded-md text-[11px] border transition-all',
                useWeb
                  ? 'bg-rd-blue-soft border-rd-blue/30 text-rd-blue'
                  : 'bg-rd-canvas border-rd-line text-rd-muted',
                'cursor-pointer hover:border-rd-blue/30'
              )}
            >
              <Globe size={11} />
              联网搜索
            </button>

            <button
              onClick={() => setAllowDegrade(!allowDegrade)}
              className={cn(
                'flex items-center gap-1.5 px-2 py-1 rounded-md text-[11px] border transition-all',
                allowDegrade
                  ? 'bg-rd-blue-soft border-rd-blue/30 text-rd-blue'
                  : 'bg-rd-canvas border-rd-line text-rd-muted',
                'cursor-pointer hover:border-rd-blue/30'
              )}
            >
              <ShieldOff size={11} />
              允许降级
            </button>
          </div>
        </div>

        {studioTasks.filter((task) => task.status !== 'completed').length > 0 && (
          <div className="mt-2.5">
            <div className="mb-1.5 flex items-center justify-between text-[10.5px] text-rd-muted">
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
      </div>

      {/* Search */}
      <div className="px-3 py-2 border-b border-rd-line flex-shrink-0">
        <div className="relative">
          <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-rd-muted" />
          <input
            type="text"
            placeholder="搜索笔记..."
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            className="w-full h-7 pl-8 pr-3 rounded-md bg-rd-canvas border border-rd-line text-xs text-rd-ink placeholder:text-rd-muted focus:border-rd-blue focus:outline-none"
          />
        </div>
      </div>

      {/* Notes / results list */}
      <div className="flex-1 overflow-y-auto px-2 py-2">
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
          <div className="flex flex-col items-center justify-center py-12 text-center text-rd-muted">
            <FileText size={30} className="mb-3 opacity-30" />
            <p className="text-xs font-medium text-rd-ink-2">暂无{typeLabels[studioTab]}</p>
            <p className="text-[11px] mt-1">点击上方按钮生成</p>
          </div>
        )}
      </div>
    </div>
  );
}

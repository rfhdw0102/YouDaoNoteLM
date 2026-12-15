import { useState, useRef, useEffect, useMemo } from 'react';
import { useNavigate } from 'react-router-dom';
import { motion, AnimatePresence } from 'framer-motion';
import {
  Plus, Search, Trash2, Edit3, Loader2, CornerDownLeft, X,
} from 'lucide-react';
import { useNotebookStore } from '../stores/useNotebookStore';
import { getErrorMessage } from '../utils/error';
import Button from '../components/ui/Button';
import Modal from '../components/ui/Modal';
import Input from '../components/ui/Input';
import ResearchComposer from '../components/ui/ResearchComposer';
import StatePanel from '../components/ui/StatePanel';
import SkeletonCard from '../components/ui/SkeletonCard';
import NotebookCard from '../components/home/NotebookCard';
import ContinueResearchCard from '../components/home/ContinueResearchCard';

const QUICK_PROMPTS = ['精读一篇论文', '整理会议纪要', '做一份阅读测验'];

export default function HomePage() {
  const navigate = useNavigate();
  const { notebooks, loading, fetchNotebooks, createNotebook, deleteNotebook, renameNotebook } = useNotebookStore();

  const [loadError, setLoadError] = useState(false);
  useEffect(() => {
    fetchNotebooks().catch(() => setLoadError(true));
  }, [fetchNotebooks]);

  // Composer
  const [draft, setDraft] = useState('');
  const composerRef = useRef<HTMLTextAreaElement>(null);

  // Modals / menu
  const [showNewModal, setShowNewModal] = useState(false);
  const [newName, setNewName] = useState('');
  const [searchQuery, setSearchQuery] = useState('');
  const [menuNotebookId, setMenuNotebookId] = useState<string | null>(null);
  const [menuPos, setMenuPos] = useState({ x: 0, y: 0 });
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [error, setError] = useState('');
  const menuRef = useRef<HTMLDivElement>(null);
  const [deleteConfirmId, setDeleteConfirmId] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);

  const filtered = notebooks.filter((n) =>
    n.name.toLowerCase().includes(searchQuery.toLowerCase())
  );

  const recent = useMemo(
    () => [...notebooks].sort((a, b) => +new Date(b.updatedAt) - +new Date(a.updatedAt)).slice(0, 2),
    [notebooks],
  );

  useEffect(() => {
    if (!menuNotebookId) return;
    const handleClick = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuNotebookId(null);
    };
    document.addEventListener('mousedown', handleClick);
    return () => document.removeEventListener('mousedown', handleClick);
  }, [menuNotebookId]);

  const handleCreate = async () => {
    if (!newName.trim()) return;
    setError('');
    try {
      await createNotebook(newName.trim());
      const { currentNotebookId } = useNotebookStore.getState();
      setNewName('');
      setShowNewModal(false);
      if (currentNotebookId) {
        navigate(`/notebook/${currentNotebookId}`);
      }
    } catch (err: any) {
      setError(getErrorMessage(err, '创建失败'));
    }
  };

  const handleComposerSend = () => {
    const q = draft.trim();
    if (!q) return;
    // 有匹配笔记本则进入最近的一个；否则新建并预填问题摘要（不新增后端接口）
    const matched = notebooks.find((n) => n.name.toLowerCase().includes(q.toLowerCase()))
      || [...notebooks].sort((a, b) => +new Date(b.updatedAt) - +new Date(a.updatedAt))[0];
    if (matched) {
      navigate(`/notebook/${matched.id}`);
    } else {
      setNewName(q.slice(0, 24));
      setShowNewModal(true);
    }
    setDraft('');
  };

  const handleOpenMenu = (e: React.MouseEvent, notebookId: string) => {
    e.stopPropagation();
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    setMenuPos({ x: rect.right, y: rect.bottom + 4 });
    setMenuNotebookId(menuNotebookId === notebookId ? null : notebookId);
  };

  const handleStartRename = (id: string, name: string) => {
    setRenamingId(id); setRenameValue(name); setMenuNotebookId(null); setError('');
  };

  const handleRename = async () => {
    if (!renamingId || !renameValue.trim()) return;
    setError('');
    try {
      await renameNotebook(renamingId, renameValue.trim());
      setRenamingId(null);
    } catch (err: any) {
      setError(getErrorMessage(err, '重命名失败'));
    }
  };

  const loadingFirst = loading && notebooks.length === 0 && !loadError;
  const isEmpty = !loading && notebooks.length === 0 && !loadError;

  return (
    <div className="rd h-full overflow-y-auto bg-rd-canvas text-rd-ink">
      <div className="max-w-[1320px] mx-auto px-10 py-[34px]">

        {/* 研究起点 */}
        <section className="max-w-[820px] mx-auto text-center mb-[34px]">
          <div className="rd-eyebrow">Research start</div>
          <h1 className="font-display text-[30px] leading-tight tracking-[-0.025em] font-bold text-rd-ink mt-2 mb-1.5">
            今天想弄懂点什么？
          </h1>
          <p className="text-sm text-rd-ink-2 mb-4">从一份资料或一个问题开始。</p>
          <div className="text-left">
            <ResearchComposer
              ref={composerRef}
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); handleComposerSend(); }
              }}
              onSend={handleComposerSend}
              placeholder="提问，或把 PDF、链接、笔记拖进来"
              scopeLabel="全部笔记本"
              attachLabel="添加资料"
              onAttach={() => { setNewName(''); setShowNewModal(true); }}
              onScopeClick={() => navigate('/')}
            />
          </div>
          <div className="flex justify-center gap-2 flex-wrap mt-3">
            {QUICK_PROMPTS.map((p) => (
              <button
                key={p}
                onClick={() => composerRef.current?.focus()}
                className="text-[11.5px] text-rd-muted border border-rd-line rounded-full px-2.5 py-[5px] bg-rd-sheet/60 hover:text-rd-blue hover:border-rd-blue/40 transition-colors cursor-pointer"
              >
                {p}
              </button>
            ))}
          </div>
        </section>

        {/* 继续研究 */}
        {recent.length > 0 && !loadingFirst && (
          <section className="mb-7">
            <div className="flex items-center gap-2.5 mb-3">
              <h2 className="text-base font-semibold text-rd-ink">继续研究</h2>
            </div>
            <div className="grid grid-cols-2 gap-3">
              {recent.map((n) => (
                <ContinueResearchCard key={n.id} notebook={n} onOpen={() => navigate(`/notebook/${n.id}`)} />
              ))}
            </div>
          </section>
        )}

        {/* 我的笔记本 */}
        <section>
          <div className="flex items-center gap-2.5 mb-3">
            <h2 className="text-base font-semibold text-rd-ink">
              我的笔记本 <span className="font-mono text-[10.5px] text-rd-muted bg-rd-hover rounded-full px-[7px] py-px">{notebooks.length}</span>
            </h2>
            <div className="ml-auto flex items-center gap-2">
              <div className="relative">
                <Search size={13} className="absolute left-2.5 top-1/2 -translate-y-1/2 text-rd-muted" />
                <input
                  type="text"
                  placeholder="搜索笔记本…"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  className="h-8 w-[190px] pl-8 pr-7 rounded-lg bg-rd-sheet border border-rd-line text-xs text-rd-ink placeholder:text-rd-muted focus:border-rd-blue focus:outline-none"
                />
                {searchQuery && (
                  <button onClick={() => setSearchQuery('')} className="absolute right-2 top-1/2 -translate-y-1/2 text-rd-muted hover:text-rd-ink cursor-pointer" aria-label="清除搜索">
                    <X size={12} />
                  </button>
                )}
              </div>
              <Button variant="secondary" size="sm" onClick={() => { setNewName(''); setShowNewModal(true); }}>
                <Plus size={14} /> 新建笔记本
              </Button>
            </div>
          </div>

          {/* 加载：骨架卡 */}
          {loadingFirst && (
            <div className="grid grid-cols-4 gap-3.5">
              {Array.from({ length: 8 }).map((_, i) => <SkeletonCard key={i} />)}
            </div>
          )}

          {/* 加载失败 */}
          {loadError && notebooks.length === 0 && (
            <StatePanel
              kind="failure"
              title="笔记本加载失败"
              description="没有获取到你的笔记本。请检查网络后重试。"
              primaryLabel="重试"
              primaryIcon={<CornerDownLeft size={14} />}
              onPrimary={() => { setLoadError(false); fetchNotebooks().catch(() => setLoadError(true)); }}
            />
          )}

          {/* 空态 */}
          {isEmpty && (
            <StatePanel
              kind="empty"
              title="还没有笔记本"
              description="把你的资料、对话和生成结果放在一起。你可以从模板开始，也可以创建空白笔记本。"
              primaryLabel="新建笔记本"
              primaryIcon={<Plus size={15} />}
              onPrimary={() => { setNewName(''); setShowNewModal(true); }}
              secondaryLabel="从模板开始"
              onSecondary={() => { setNewName('研究模板：'); setShowNewModal(true); }}
            />
          )}

          {/* 搜索无结果 */}
          {!loadingFirst && notebooks.length > 0 && filtered.length === 0 && (
            <StatePanel
              kind="empty"
              title="没有匹配的笔记本"
              description={`没有名称包含「${searchQuery}」的笔记本。`}
              primaryLabel="清除搜索"
              onPrimary={() => setSearchQuery('')}
            />
          )}

          {/* 四列网格 */}
          {!loadingFirst && filtered.length > 0 && (
            <div className="grid grid-cols-4 gap-3.5">
              {filtered.map((nb, i) => (
                <NotebookCard
                  key={nb.id}
                  notebook={nb}
                  index={i}
                  onOpen={() => navigate(`/notebook/${nb.id}`)}
                  onMenu={(e) => handleOpenMenu(e, nb.id)}
                />
              ))}
              <button
                onClick={() => { setNewName(''); setShowNewModal(true); }}
                className="min-h-[146px] flex flex-col items-center justify-center gap-2 rounded-[16px] border border-dashed border-rd-line-strong text-rd-ink-2 hover:border-rd-blue/50 hover:text-rd-blue hover:bg-rd-blue-soft/40 transition-colors cursor-pointer"
              >
                <span className="w-[34px] h-[34px] rounded-[10px] bg-rd-hover grid place-items-center"><Plus size={18} /></span>
                <span className="text-[13px] font-medium">创建新笔记本</span>
                <span className="text-[11px] text-rd-muted">把资料、对话和结果放在一起</span>
              </button>
            </div>
          )}
        </section>
      </div>

      {/* Context menu */}
      <AnimatePresence>
        {menuNotebookId && (
          <motion.div ref={menuRef} initial={{ opacity: 0, scale: 0.95 }} animate={{ opacity: 1, scale: 1 }} exit={{ opacity: 0, scale: 0.95 }}
            className="fixed w-40 bg-rd-sheet border border-rd-line rounded-[12px] shadow-2xl z-[100] py-1.5 overflow-hidden"
            style={{ left: menuPos.x - 160, top: menuPos.y }}>
            <button onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); const nb = notebooks.find(n => n.id === menuNotebookId); if (nb) handleStartRename(nb.id, nb.name); }}
              className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-ink-2 hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer">
              <Edit3 size={14} /> 重命名
            </button>
            <div className="border-t border-rd-line my-0.5" />
            <button onMouseDown={(e) => { e.preventDefault(); e.stopPropagation(); if (menuNotebookId) { setDeleteConfirmId(menuNotebookId); setMenuNotebookId(null); } }}
              className="w-full flex items-center gap-2.5 px-4 py-2 text-sm text-rd-danger hover:bg-rd-danger-soft transition-colors cursor-pointer">
              <Trash2 size={14} /> 删除
            </button>
          </motion.div>
        )}
      </AnimatePresence>

      <Modal open={showNewModal} onClose={() => { setShowNewModal(false); setError(''); }} title="新建笔记本" size="sm">
        <div className="space-y-4">
          <Input label="笔记本名称" placeholder="输入笔记本名称..." value={newName} onChange={(e) => { setNewName(e.target.value); setError(''); }} onKeyDown={(e) => e.key === 'Enter' && handleCreate()} autoFocus />
          {error && <p className="text-sm text-rd-danger">{error}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => { setShowNewModal(false); setError(''); }}>取消</Button>
            <Button onClick={handleCreate} disabled={!newName.trim()}>创建</Button>
          </div>
        </div>
      </Modal>

      {/* Rename Modal */}
      <Modal open={!!renamingId} onClose={() => { setRenamingId(null); setError(''); }} title="重命名笔记本" size="sm">
        <div className="space-y-4">
          <Input label="笔记本名称" placeholder="输入新名称..." value={renameValue}
            onChange={(e) => { setRenameValue(e.target.value); setError(''); }}
            onKeyDown={(e) => e.key === 'Enter' && handleRename()} autoFocus />
          {error && <p className="text-sm text-rd-danger">{error}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => { setRenamingId(null); setError(''); }}>取消</Button>
            <Button onClick={handleRename} disabled={!renameValue.trim()}>确定</Button>
          </div>
        </div>
      </Modal>

      {/* Error toast */}
      <AnimatePresence>
        {error && !showNewModal && !renamingId && (
          <motion.div initial={{ opacity: 0, y: 20 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: 20 }}
            className="fixed bottom-6 left-1/2 -translate-x-1/2 z-50 px-4 py-2.5 rounded-xl bg-rd-danger-soft border border-rd-danger/25 text-sm text-rd-danger shadow-lg">
            {error}
            <button onClick={() => setError('')} className="ml-3 text-rd-danger/60 hover:text-rd-danger cursor-pointer">✕</button>
          </motion.div>
        )}
      </AnimatePresence>

      {/* Delete confirmation modal */}
      <AnimatePresence>
        {deleteConfirmId && (
          <>
            <div className="fixed inset-0 bg-black/50 z-50" onClick={() => !deleting && setDeleteConfirmId(null)} />
            <motion.div
              initial={{ opacity: 0, scale: 0.95 }}
              animate={{ opacity: 1, scale: 1 }}
              exit={{ opacity: 0, scale: 0.95 }}
              className="fixed top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 z-50 w-[400px] bg-rd-sheet rounded-[18px] border border-rd-line shadow-2xl p-6"
            >
              <div className="flex items-center gap-3 mb-4">
                <div className="w-10 h-10 rounded-full bg-rd-danger-soft flex items-center justify-center">
                  <Trash2 size={20} className="text-rd-danger" />
                </div>
                <h3 className="text-lg font-semibold text-rd-ink">确认删除笔记本</h3>
              </div>
              <div className="mb-6 p-4 rounded-xl bg-rd-warning-soft border border-rd-warning/25">
                <p className="text-sm text-rd-warning font-medium mb-2">⚠️ 此操作不可逆！</p>
                <p className="text-sm text-rd-ink-2">
                  删除后，该笔记本下的所有资料、对话和笔记都将被永久删除，且无法恢复。
                </p>
              </div>
              <div className="flex justify-end gap-3">
                <Button variant="ghost" onClick={() => setDeleteConfirmId(null)} disabled={deleting}>取消</Button>
                <Button
                  variant="danger"
                  onClick={async () => {
                    setDeleting(true);
                    try {
                      await deleteNotebook(deleteConfirmId);
                      setDeleteConfirmId(null);
                    } catch (err) {
                      setError(getErrorMessage(err, '删除失败'));
                    } finally {
                      setDeleting(false);
                    }
                  }}
                  disabled={deleting}
                >
                  {deleting ? (<><Loader2 size={14} className="animate-spin" />删除中...</>) : '确认删除'}
                </Button>
              </div>
            </motion.div>
          </>
        )}
      </AnimatePresence>
    </div>
  );
}

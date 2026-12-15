import { useEffect, useState } from 'react';
import { useParams, useNavigate } from 'react-router-dom';
import { motion, AnimatePresence } from 'framer-motion';
import { useNotebookStore } from '../stores/useNotebookStore';
import { getErrorMessage } from '../utils/error';
import SourcesPanel from '../components/notebook/SourcesPanel';
import ChatPanel from '../components/notebook/ChatPanel';
import NotesPanel from '../components/notebook/NotesPanel';
import ResizablePanel from '../components/ui/ResizablePanel';
import StatePanel, { Skeleton } from '../components/ui/StatePanel';

export default function NotebookPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const { setCurrentNotebook, getCurrentNotebook, renameNotebook, fetchNotebooks, stopGeneration } = useNotebookStore();

  const [editingName, setEditingName] = useState(false);
  const [notebookName, setNotebookName] = useState('');
  const [renameError, setRenameError] = useState('');
  const [isLoading, setIsLoading] = useState(true);
  const [loadError, setLoadError] = useState(false);

  const loadNotebook = async () => {
    if (!id) return;
    setIsLoading(true);
    setLoadError(false);
    try {
      // 先确保笔记本列表已加载
      const { notebooks } = useNotebookStore.getState();
      if (notebooks.length === 0) {
        await fetchNotebooks();
      }
      await setCurrentNotebook(id);
    } catch {
      setLoadError(true);
    } finally {
      setIsLoading(false);
    }
  };

  useEffect(() => {
    // 异步加载：加载中状态在 microtask 内设置，避免 effect 内同步 setState
    void Promise.resolve().then(loadNotebook);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  // 离开笔记本页面时，停止正在进行的流式生成
  useEffect(() => {
    return () => {
      const { streamingConversationId, currentNotebookId } = useNotebookStore.getState();
      if (streamingConversationId && currentNotebookId) {
        console.log('[NotebookPage] 组件卸载，停止流式生成:', streamingConversationId);
        stopGeneration(currentNotebookId, streamingConversationId).catch(() => {});
      }
    };
  }, [stopGeneration]);

  const notebook = getCurrentNotebook();

  useEffect(() => {
    if (notebook) setNotebookName(notebook.name);
  }, [notebook?.name]);

  const handleFinishRename = async () => {
    if (!notebook || !id) return;
    if (notebookName.trim() && notebookName.trim() !== notebook.name) {
      try {
        await renameNotebook(id, notebookName.trim());
        setRenameError('');
      } catch (err: any) {
        setRenameError(getErrorMessage(err, '重命名失败'));
        setNotebookName(notebook.name);
        return;
      }
    }
    setEditingName(false);
  };

  if (isLoading) {
    return (
      <div className="rd h-full bg-rd-canvas p-4 flex gap-3" aria-busy="true">
        <div className="w-1/4 bg-rd-rail rounded-xl p-3 space-y-2">
          {Array.from({ length: 6 }).map((_, i) => <Skeleton key={i} className="h-9 w-full" />)}
        </div>
        <div className="flex-1 bg-rd-sheet rounded-xl p-4 space-y-3">
          <Skeleton className="h-4 w-40" />
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-3/4" />
        </div>
        <div className="w-1/4 bg-rd-rail rounded-xl p-3 space-y-2">
          {Array.from({ length: 4 }).map((_, i) => <Skeleton key={i} className="h-16 w-full" />)}
        </div>
      </div>
    );
  }

  if (loadError || !notebook || !id) {
    return (
      <div className="rd h-full bg-rd-canvas">
        <StatePanel
          kind="failure"
          title="无法打开这个笔记本"
          description="笔记本可能已被删除，或你没有查看权限。你的其他笔记本不受影响。"
          primaryLabel="重试"
          onPrimary={loadNotebook}
          secondaryLabel="返回首页"
          onSecondary={() => navigate('/')}
        />
      </div>
    );
  }

  return (
    <motion.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="rd h-full flex flex-col bg-rd-canvas text-rd-ink">
      {/* Three columns: 2.5 : 5 : 2.5（可拖拽，默认 25% / 50% / 25%），12px 栏间距 */}
      <div className="flex-1 min-h-0 overflow-hidden bg-rd-canvas p-3 flex gap-3">
        <ResizablePanel defaultWidth={25} minWidth={15} maxWidth={40} gapPx={12} direction="right" className="rounded-[16px] border border-rd-line overflow-hidden">
          <SourcesPanel />
        </ResizablePanel>
        <div className="flex-1 min-w-0 overflow-hidden rounded-[16px] border border-rd-line bg-rd-sheet">
          <ChatPanel
            notebookName={notebook.name}
            notebookNameInput={notebookName}
            setNotebookNameInput={setNotebookName}
            editingName={editingName}
            setEditingName={setEditingName}
            onFinishRename={handleFinishRename}
            sourcesCount={notebook.sources.length}
            onBackHome={() => navigate('/')}
          />
        </div>
        <ResizablePanel defaultWidth={25} minWidth={15} maxWidth={40} gapPx={12} direction="left" className="rounded-[16px] border border-rd-line overflow-hidden">
          <NotesPanel />
        </ResizablePanel>
      </div>

      {/* Rename error toast */}
      <AnimatePresence>
        {renameError && (
          <motion.div initial={{ opacity: 0, y: 20 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: 20 }}
            className="fixed bottom-6 left-1/2 -translate-x-1/2 z-50 px-4 py-2.5 rounded-xl bg-rd-danger-soft border border-rd-danger/25 text-sm text-rd-danger shadow-lg">
            {renameError}
            <button onClick={() => setRenameError('')} className="ml-3 text-rd-danger/60 hover:text-rd-danger cursor-pointer">✕</button>
          </motion.div>
        )}
      </AnimatePresence>
    </motion.div>
  );
}

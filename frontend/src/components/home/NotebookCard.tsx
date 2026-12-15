import { motion } from 'framer-motion';
import { BookOpen, MoreHorizontal, ArrowRight } from 'lucide-react';
import { cn } from '../../utils/cn';
import { spineColor } from '../../utils/spine';
import { formatDate } from '../../utils/format';
import type { Notebook } from '../../types';

interface NotebookCardProps {
  notebook: Notebook;
  onOpen: () => void;
  onMenu?: (e: React.MouseEvent) => void;
  index?: number;
}

/** 折角书签笔记本卡：书脊 + 折角 + 类型图标 + 元信息。书脊色只表达身份。 */
export default function NotebookCard({ notebook, onOpen, onMenu, index = 0 }: NotebookCardProps) {
  const spine = spineColor(notebook.id);
  const sources = notebook.sources?.length ?? 0;
  const conversations = notebook.conversations?.length ?? 0;

  return (
    <motion.div
      role="button"
      tabIndex={0}
      initial={{ opacity: 0, y: 8 }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ delay: Math.min(index * 0.03, 0.24), duration: 0.18, ease: 'easeOut' }}
      onClick={onOpen}
      onKeyDown={(e) => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault();
          onOpen();
        }
      }}
      style={{ ['--rd-spine' as string]: spine }}
      className={cn(
        'group relative overflow-hidden bg-rd-sheet border border-rd-line rounded-[16px] p-[17px] text-left min-h-[146px]',
        'flex flex-col cursor-pointer transition-[transform,border-color,box-shadow] duration-200 ease-out',
        'hover:-translate-y-[3px] hover:shadow-[var(--rd-shadow)] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-rd-blue',
        'rd-spine',
      )}
    >
      <span className="rd-fold" aria-hidden />
      <div className="flex items-start justify-between mb-3">
        <div
          className="w-[34px] h-[34px] rounded-[10px] grid place-items-center"
          style={{ backgroundColor: `color-mix(in srgb, ${spine} 10%, var(--color-rd-sheet))`, color: spine }}
        >
          <BookOpen size={17} />
        </div>
        {onMenu && (
          <button
            onClick={(e) => { e.stopPropagation(); onMenu(e); }}
            aria-label="更多操作"
            className="opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 p-1 rounded-md hover:bg-rd-hover transition-opacity cursor-pointer"
          >
            <MoreHorizontal size={15} className="text-rd-muted" />
          </button>
        )}
      </div>
      <h3 className="text-sm font-semibold text-rd-ink mb-0.5 truncate">{notebook.name}</h3>
      <p className="text-[11.5px] text-rd-muted truncate">
        {notebook.description || `${sources} 个来源 · ${conversations} 次对话`}
      </p>
      <footer className="mt-auto pt-3 flex items-center justify-between text-[10.5px] text-rd-muted">
        <span>{formatDate(notebook.updatedAt)}</span>
        <span className="inline-flex items-center gap-1 text-rd-blue opacity-0 -translate-x-1 transition-all duration-200 ease-out group-hover:opacity-100 group-hover:translate-x-0 group-focus-within:opacity-100 group-focus-within:translate-x-0">
          打开 <ArrowRight size={11} />
        </span>
      </footer>
    </motion.div>
  );
}

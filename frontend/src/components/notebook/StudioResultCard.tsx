import { motion } from 'framer-motion';
import { Download, ArrowRight, MoreHorizontal } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { cn } from '../../utils/cn';
import { formatDate } from '../../utils/format';
import type { NoteType } from '../../types';

const TYPE_META: Record<NoteType, { label: string; gradient: string }> = {
  note: { label: '笔记', gradient: 'from-blue-400/20 to-cyan-400/20 text-blue-500' },
  mindmap: { label: '导图', gradient: 'from-teal/20 to-emerald-400/20 text-teal' },
  ppt: { label: '演示', gradient: 'from-purple-500/20 to-pink-400/20 text-purple-400' },
  quiz: { label: '测验', gradient: 'from-orange-400/20 to-amber-400/20 text-orange-400' },
};

interface StudioResultCardProps {
  title: string;
  type: NoteType;
  icon: LucideIcon;
  updatedAt: string;
  isSource?: boolean;
  onOpen: () => void;
  onExport?: () => void;
  onMenu?: (e: React.MouseEvent) => void;
  menu?: React.ReactNode;
  editing?: boolean;
  editValue?: string;
  onEditChange?: (value: string) => void;
  onEditFinish?: () => void;
}

/** Studio 结果卡：标题、类型、时间、打开 / 导出。 */
export default function StudioResultCard({
  title,
  type,
  icon: Icon,
  updatedAt,
  isSource,
  onOpen,
  onExport,
  onMenu,
  menu,
  editing,
  editValue,
  onEditChange,
  onEditFinish,
}: StudioResultCardProps) {
  const meta = TYPE_META[type];
  return (
    <motion.div
      layout
      initial={{ opacity: 0, x: 8 }}
      animate={{ opacity: 1, x: 0 }}
      exit={{ opacity: 0, x: 8 }}
      className="group border border-rd-line rounded-[12px] bg-rd-sheet mb-2 overflow-hidden hover:border-rd-blue/35 transition-colors"
    >
      <button onClick={onOpen} className="w-full flex items-center gap-2 p-2.5 text-left cursor-pointer">
        <span className={cn('w-7 h-7 rounded-lg grid place-items-center flex-shrink-0 bg-gradient-to-br', meta.gradient)}>
          <Icon size={14} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-center gap-1.5 min-w-0">
            {editing ? (
              <input
                autoFocus
                value={editValue ?? ''}
                onChange={(e) => onEditChange?.(e.target.value)}
                onBlur={onEditFinish}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') onEditFinish?.();
                  e.stopPropagation();
                }}
                onClick={(e) => e.stopPropagation()}
                className="min-w-0 flex-1 bg-transparent text-[11.5px] text-rd-ink outline-none border-b border-rd-blue"
              />
            ) : (
              <span className="text-[11.5px] font-semibold text-rd-ink truncate">{title}</span>
            )}
            <span className="text-[10px] text-rd-muted bg-rd-hover px-1.5 py-px rounded-full whitespace-nowrap">{meta.label}</span>
          </span>
          <span className="block text-[10px] text-rd-muted mt-0.5">
            {formatDate(updatedAt)}{isSource ? ' · 已设为来源' : ''}
          </span>
        </span>
        <ArrowRight size={13} className="text-rd-muted opacity-0 group-hover:opacity-100 transition-opacity flex-shrink-0" />
        {onMenu && (
          <button
            onClick={(e) => { e.stopPropagation(); onMenu(e); }}
            className="p-0.5 rounded text-rd-muted hover:text-rd-ink hover:bg-rd-hover transition-colors cursor-pointer flex-shrink-0"
            aria-label="更多操作"
          >
            <MoreHorizontal size={13} />
          </button>
        )}
      </button>
      {menu}
      {onExport && (
        <div className="px-2.5 pb-2 flex justify-end">
          <button
            onClick={onExport}
            className="inline-flex items-center gap-1 text-[10px] text-rd-muted hover:text-rd-blue transition-colors cursor-pointer"
          >
            <Download size={11} /> 导出
          </button>
        </div>
      )}
    </motion.div>
  );
}

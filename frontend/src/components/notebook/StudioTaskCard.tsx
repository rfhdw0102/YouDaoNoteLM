import { motion } from 'framer-motion';
import { Sparkles, Loader2, X } from 'lucide-react';
import { cn } from '../../utils/cn';

export type StudioTaskState = 'pending' | 'running' | 'completed' | 'failed' | 'cancelled';

interface StudioTaskCardProps {
  title: string;
  state: StudioTaskState;
  /** 有真实进度（0–100）才显示进度条与百分比 */
  progress?: number;
  stage?: string;
  error?: string;
  onCancel?: () => void;
  onRetry?: () => void;
  index?: number;
}

const STATE_LABEL: Record<StudioTaskState, { text: string; cls: string }> = {
  pending: { text: '排队中', cls: 'bg-rd-hover text-rd-ink-2' },
  running: { text: '生成中', cls: 'bg-rd-blue-soft text-rd-blue' },
  completed: { text: '已完成', cls: 'bg-rd-success-soft text-rd-success' },
  failed: { text: '生成失败', cls: 'bg-rd-danger-soft text-rd-danger' },
  cancelled: { text: '已取消', cls: 'bg-rd-hover text-rd-muted' },
};

/** Studio 任务卡：状态徽章 + 阶段 + 进度（真实值）+ 取消 / 重试。 */
export default function StudioTaskCard({
  title,
  state,
  progress,
  stage,
  error,
  onCancel,
  onRetry,
  index,
}: StudioTaskCardProps) {
  const label = STATE_LABEL[state];
  const showProgress = typeof progress === 'number' && (state === 'running' || state === 'pending');
  const isActive = state === 'running' || state === 'pending';

  return (
    <motion.div
      layout
      initial={{ opacity: 0, y: 4 }}
      animate={{ opacity: 1, y: 0 }}
      exit={{ opacity: 0, y: -4 }}
      className={cn(
        'border bg-rd-sheet rounded-[12px] p-2.5 mb-2.5',
        state === 'failed' ? 'border-rd-danger/30' : 'border-rd-blue/25',
      )}
    >
      <header className="flex items-center gap-1.5 text-[11.5px] font-semibold text-rd-ink">
        {state === 'running' ? (
          <Loader2 size={13} className="text-rd-blue animate-spin" />
        ) : (
          <Sparkles size={13} className="text-rd-blue" />
        )}
        <span className="truncate flex-1">{index ? `${index}. ${title}` : title}</span>
        <span className={cn('inline-flex items-center px-2 py-0.5 rounded-full text-[10.5px] font-medium whitespace-nowrap', label.cls)}>
          {label.text}
        </span>
      </header>

      {showProgress && (
        <>
          <div
            className="h-1 rounded-full bg-rd-hover overflow-hidden mt-2 mb-1"
            role="progressbar"
            aria-valuenow={typeof progress === 'number' ? Math.round(progress) : undefined}
            aria-valuemin={0}
            aria-valuemax={100}
          >
            <div
              className={cn('h-full rounded-full bg-rd-blue transition-[width] duration-300', typeof progress !== 'number' && 'w-1/3 animate-pulse')}
              style={typeof progress === 'number' ? { width: `${Math.min(100, Math.max(0, progress))}%` } : undefined}
            />
          </div>
          <small className="text-[10px] text-rd-muted">
            {stage || (state === 'pending' ? '排队等待中…' : '正在生成…')}
            {typeof progress === 'number' && ` · ${Math.round(progress)}%`}
          </small>
        </>
      )}

      {state === 'failed' && error && (
        <p className="text-[10.5px] text-rd-danger mt-1.5 leading-relaxed line-clamp-2">{error}</p>
      )}

      {(isActive || state === 'failed') && (
        <div className="flex items-center justify-end gap-2 mt-2">
          {state === 'failed' && onRetry && (
            <button onClick={onRetry} className="text-[10.5px] text-rd-blue hover:underline cursor-pointer">重试</button>
          )}
          {onCancel && (
            <button onClick={onCancel} className="inline-flex items-center gap-0.5 text-[10.5px] text-rd-muted hover:text-rd-danger cursor-pointer" aria-label="取消或删除任务">
              <X size={11} /> {state === 'failed' ? '移除' : '取消'}
            </button>
          )}
        </div>
      )}
    </motion.div>
  );
}

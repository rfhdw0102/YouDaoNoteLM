import type { ReactNode } from 'react';
import { motion } from 'framer-motion';
import {
  BookOpen, Clock, AlertTriangle, Lock, RefreshCw, type LucideIcon,
} from 'lucide-react';
import { cn } from '../../utils/cn';
import Button from './Button';

export type StateKind = 'empty' | 'loading' | 'partial' | 'failure' | 'forbidden' | 'timeout';

const STATE_META: Record<
  StateKind,
  { icon: LucideIcon; tone: 'neutral' | 'error' | 'warn' }
> = {
  empty: { icon: BookOpen, tone: 'neutral' },
  loading: { icon: Clock, tone: 'neutral' },
  partial: { icon: AlertTriangle, tone: 'warn' },
  failure: { icon: AlertTriangle, tone: 'error' },
  forbidden: { icon: Lock, tone: 'warn' },
  timeout: { icon: Clock, tone: 'warn' },
};

interface StatePanelProps {
  kind: StateKind;
  title: string;
  description?: string;
  actions?: ReactNode;
  /** 主操作按钮 */
  primaryLabel?: string;
  onPrimary?: () => void;
  primaryIcon?: ReactNode;
  /** 次操作按钮 */
  secondaryLabel?: string;
  onSecondary?: () => void;
  className?: string;
}

/**
 * 六类状态面板：空 / 加载 / 部分失败 / 完全失败 / 无权限 / 超时。
 * 原则：不伪装成功；不无限 spinner；错误给原因与下一步。
 */
export default function StatePanel({
  kind,
  title,
  description,
  actions,
  primaryLabel,
  onPrimary,
  primaryIcon,
  secondaryLabel,
  onSecondary,
  className,
}: StatePanelProps) {
  const { icon: Icon, tone } = STATE_META[kind];
  const isLoading = kind === 'loading';

  return (
    <div className={cn('min-h-[440px] grid place-items-center p-9 bg-rd-canvas', className)}>
      <motion.div
        initial={{ opacity: 0, y: 6 }}
        animate={{ opacity: 1, y: 0 }}
        transition={{ duration: 0.18, ease: 'easeOut' }}
        role={kind === 'failure' || kind === 'partial' ? 'alert' : 'status'}
        className="w-full max-w-[440px] text-center rounded-[18px] border border-rd-line bg-rd-sheet p-8 shadow-[var(--rd-shadow)]"
      >
        <div
          className={cn(
            'w-[52px] h-[52px] rounded-[16px] grid place-items-center mx-auto mb-3.5',
            tone === 'neutral' && 'bg-rd-blue-soft text-rd-blue',
            tone === 'error' && 'bg-rd-danger-soft text-rd-danger',
            tone === 'warn' && 'bg-rd-warning-soft text-rd-warning',
          )}
        >
          {isLoading ? (
            <RefreshCw size={22} className="animate-spin" />
          ) : (
            <Icon size={22} />
          )}
        </div>
        <h2 className="text-lg font-semibold text-rd-ink">{title}</h2>
        {description && (
          <p className="text-[13px] text-rd-ink-2 mt-1.5 mb-4 leading-relaxed">{description}</p>
        )}
        {actions ? (
          <div className="flex justify-center gap-2 flex-wrap">{actions}</div>
        ) : (
          (primaryLabel || secondaryLabel) && (
            <div className="flex justify-center gap-2 flex-wrap">
              {secondaryLabel && (
                <Button variant="secondary" size="sm" onClick={onSecondary}>
                  {secondaryLabel}
                </Button>
              )}
              {primaryLabel && (
                <Button variant="primary" size="sm" onClick={onPrimary} loading={isLoading}>
                  {primaryIcon}
                  {primaryLabel}
                </Button>
              )}
            </div>
          )
        )}
      </motion.div>
    </div>
  );
}

/** 行内横幅：用于部分失败 / 错误原因，保留可用内容 */
export function StateBanner({
  tone = 'warn',
  children,
  action,
  className,
}: {
  tone?: 'warn' | 'error' | 'info';
  children: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div
      role={tone === 'error' ? 'alert' : 'status'}
      className={cn(
        'flex items-center gap-2.5 px-3 py-2.5 rounded-[10px] text-xs border',
        tone === 'warn' && 'bg-rd-warning-soft border-rd-warning/30 text-rd-warning',
        tone === 'error' && 'bg-rd-danger-soft border-rd-danger/30 text-rd-danger',
        tone === 'info' && 'bg-rd-blue-soft border-transparent text-rd-blue',
        className,
      )}
    >
      <span className="flex-1 min-w-0">{children}</span>
      {action && <span className="flex-shrink-0">{action}</span>}
    </div>
  );
}

/** 骨架块 */
export function Skeleton({ className }: { className?: string }) {
  return <div className={cn('rd-skeleton', className)} aria-hidden />;
}

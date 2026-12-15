import { type ReactNode } from 'react';
import { cn } from '../../utils/cn';

interface BadgeProps {
  children: ReactNode;
  variant?: 'default' | 'accent' | 'success' | 'warning' | 'error';
  className?: string;
}

export default function Badge({ children, variant = 'default', className }: BadgeProps) {
  return (
    <span
      className={cn(
        'inline-flex items-center px-2 py-0.5 rounded-full text-xs font-medium',
        variant === 'default' && 'bg-bg-hover text-text-secondary',
        variant === 'accent' && 'bg-accent-glow text-accent-light',
        variant === 'success' && 'bg-success/10 text-success',
        variant === 'warning' && 'bg-warning/10 text-warning',
        variant === 'error' && 'bg-error/10 text-error',
        // Research Desk overrides (scoped by .rd)
        'rd:gap-1 rd:px-2 rd:py-0.5 rd:text-[11px] rd:whitespace-nowrap',
        variant === 'default' && 'rd:bg-rd-hover rd:text-rd-ink-2',
        variant === 'accent' && 'rd:bg-rd-blue-soft rd:text-rd-blue',
        variant === 'success' && 'rd:bg-rd-success-soft rd:text-rd-success',
        variant === 'warning' && 'rd:bg-rd-warning-soft rd:text-rd-warning',
        variant === 'error' && 'rd:bg-rd-danger-soft rd:text-rd-danger',
        className
      )}
    >
      {children}
    </span>
  );
}

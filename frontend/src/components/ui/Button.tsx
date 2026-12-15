import { forwardRef, type ButtonHTMLAttributes } from 'react';
import { cn } from '../../utils/cn';

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger' | 'outline';
  size?: 'sm' | 'md' | 'lg';
  loading?: boolean;
}

/**
 * 默认样式保持旧版，供 ProfilePage 等未改造区域使用。
 * Research Desk 页面由根容器 .rd 触发 rd:* 覆盖，避免样式泄漏。
 */
const Button = forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant = 'primary', size = 'md', loading, disabled, children, ...props }, ref) => {
    return (
      <button
        ref={ref}
        disabled={disabled || loading}
        className={cn(
          'inline-flex items-center justify-center gap-2 rounded-lg font-medium transition-all duration-200 cursor-pointer',
          'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent',
          'disabled:opacity-50 disabled:cursor-not-allowed',
          // Legacy variants (ProfilePage baseline)
          variant === 'primary' && 'bg-accent text-white hover:bg-accent-light active:bg-accent-dark shadow-lg shadow-accent/20',
          variant === 'secondary' && 'bg-bg-card text-text-primary border border-border-light hover:bg-bg-hover hover:border-border-active',
          variant === 'ghost' && 'text-text-secondary hover:text-text-primary hover:bg-bg-hover',
          variant === 'danger' && 'bg-error/10 text-error border border-error/30 hover:bg-error/20',
          variant === 'outline' && 'border border-border-light text-text-primary hover:bg-bg-hover hover:border-accent/50',
          size === 'sm' && 'h-8 px-3 text-sm',
          size === 'md' && 'h-10 px-4 text-sm',
          size === 'lg' && 'h-12 px-6 text-base',
          // Research Desk overrides (scoped by .rd)
          'rd:rounded-[10px] rd:transition-colors rd:duration-150 rd:ease-out rd:focus-visible:outline-rd-blue',
          variant === 'primary' && 'rd:bg-rd-blue rd:text-white rd:hover:bg-rd-blue-dark rd:active:bg-rd-blue-dark rd:shadow-none',
          variant === 'secondary' && 'rd:bg-rd-sheet rd:text-rd-ink-2 rd:border-rd-line-strong rd:hover:bg-rd-hover rd:hover:text-rd-ink rd:hover:border-rd-line-strong',
          variant === 'ghost' && 'rd:bg-transparent rd:text-rd-ink-2 rd:hover:bg-rd-hover rd:hover:text-rd-ink',
          variant === 'danger' && 'rd:bg-rd-danger rd:text-white rd:border-rd-danger rd:hover:bg-rd-danger',
          variant === 'outline' && 'rd:bg-rd-sheet rd:text-rd-ink-2 rd:border-rd-line-strong rd:hover:bg-rd-hover rd:hover:text-rd-ink',
          size === 'sm' && 'rd:h-[30px] rd:px-2.5 rd:text-xs rd:rounded-lg',
          size === 'md' && 'rd:h-[38px] rd:px-3.5 rd:text-[13.5px]',
          size === 'lg' && 'rd:h-11 rd:px-5 rd:text-sm',
          className
        )}
        {...props}
      >
        {loading && (
          <svg className="animate-spin h-4 w-4" viewBox="0 0 24 24" fill="none" aria-hidden>
            <circle className="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" strokeWidth="4" />
            <path className="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4z" />
          </svg>
        )}
        {children}
      </button>
    );
  }
);

Button.displayName = 'Button';
export default Button;

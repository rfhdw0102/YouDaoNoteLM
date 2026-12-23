import { forwardRef, useState, type InputHTMLAttributes } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import { cn } from '../../utils/cn';

interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  label?: string;
  error?: string;
  icon?: React.ReactNode;
}

const Input = forwardRef<HTMLInputElement, InputProps>(
  ({ className, label, error, icon, type, autoComplete, ...props }, ref) => {
    const [show, setShow] = useState(false);
    const isPassword = type === 'password';
    const effectiveType = isPassword ? (show ? 'text' : 'password') : type;

    return (
      <div className="flex flex-col gap-1.5">
        {label && (
          <label className="text-sm font-medium text-text-secondary rd:text-[11.5px] rd:text-rd-ink-2">{label}</label>
        )}
        <div className="relative">
          {icon && (
            <div className="absolute left-3 top-1/2 -translate-y-1/2 text-text-muted rd:text-rd-muted">
              {icon}
            </div>
          )}
          {/* 隐藏的假 input 消耗浏览器自动填充（Chrome 会优先填这些，保护真实输入框不被填充登录密码） */}
          {isPassword && (
            <>
              <input type="text" style={{ display: 'none' }} autoComplete="username" aria-hidden tabIndex={-1} />
              <input type="password" style={{ display: 'none' }} autoComplete="new-password" aria-hidden tabIndex={-1} />
            </>
          )}
          <input
            ref={ref}
            type={effectiveType}
            autoComplete={autoComplete ?? (isPassword ? 'new-password' : 'off')}
            className={cn(
              'w-full h-10 rounded-lg border bg-bg-tertiary text-text-primary placeholder:text-text-muted',
              'border-border-light focus:border-accent focus:ring-1 focus:ring-accent/30',
              'transition-all duration-200 outline-none',
              'text-sm',
              icon ? 'pl-10' : 'pl-4',
              isPassword ? 'pr-10' : 'pr-4',
              error && 'border-error focus:border-error focus:ring-error/30',
              // Research Desk overrides (scoped by .rd)
              'rd:rounded-[9px] rd:bg-rd-canvas rd:text-rd-ink rd:placeholder:text-rd-muted',
              'rd:border-rd-line-strong rd:focus:border-rd-blue rd:focus:ring-[3px] rd:focus:ring-rd-blue/10',
              'rd:transition-colors rd:duration-150 rd:text-[13px]',
              icon ? 'rd:pl-10' : 'rd:pl-3',
              isPassword ? 'rd:pr-10' : 'rd:pr-3',
              error && 'rd:border-rd-danger rd:focus:border-rd-danger rd:focus:ring-rd-danger/10',
              className
            )}
            {...props}
          />
          {isPassword && (
            <button
              type="button"
              onClick={() => setShow((s) => !s)}
              aria-label={show ? '隐藏密码' : '显示密码'}
              aria-pressed={show}
              title={show ? '隐藏密码' : '显示密码'}
              className="absolute right-2.5 top-1/2 -translate-y-1/2 p-1 rounded-md flex items-center justify-center text-text-muted hover:text-text-primary transition-colors cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent rd:text-rd-muted rd:hover:text-rd-ink rd:focus-visible:outline-rd-blue"
            >
              {show ? <EyeOff size={18} aria-hidden /> : <Eye size={18} aria-hidden />}
            </button>
          )}
        </div>
        {error && <p className="text-xs text-error rd:text-rd-danger">{error}</p>}
      </div>
    );
  }
);

Input.displayName = 'Input';
export default Input;

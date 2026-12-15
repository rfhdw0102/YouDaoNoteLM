import { forwardRef, useRef, type ReactNode, type TextareaHTMLAttributes } from 'react';
import { ArrowUp, Square, Layers, Paperclip } from 'lucide-react';
import { cn } from '../../utils/cn';

interface ResearchComposerProps
  extends Omit<TextareaHTMLAttributes<HTMLTextAreaElement>, 'onSubmit'> {
  /** 紧凑模式（工作台底部） */
  compact?: boolean;
  /** 发送中：发送键切换为停止键 */
  streaming?: boolean;
  onSend: () => void;
  onStop?: () => void;
  /** 范围 chip 文案，如「3 个来源」 */
  scopeLabel?: string;
  onScopeClick?: () => void;
  /** 附件入口：仅显示纸 clip 图标（次要快捷入口，不再使用文字 chip） */
  attachIcon?: boolean;
  /** 附件入口的无障碍名称 / title */
  attachLabel?: string;
  onAttach?: () => void;
  /** 底部左侧补充控件（模型选择等） */
  leading?: ReactNode;
  /** 额外禁用发送（如未配置 LLM） */
  sendDisabled?: boolean;
  /** 发送键禁用原因（无障碍） */
  sendDisabledReason?: string;
}

/**
 * 研究起点 Composer：textarea + 范围 chip + 附件图标（可选）+ 发送 / 停止。
 * 不持有业务 API，发送态由调用方通过 value / onSend 控制。
 */
const ResearchComposer = forwardRef<HTMLTextAreaElement, ResearchComposerProps>(
  (
    {
      compact,
      streaming,
      onSend,
      onStop,
      scopeLabel,
      onScopeClick,
      attachIcon,
      attachLabel,
      onAttach,
      leading,
      sendDisabled,
      value,
      className,
      placeholder,
      onKeyDown,
      sendDisabledReason,
      ...props
    },
    ref,
  ) => {
    const innerRef = useRef<HTMLTextAreaElement | null>(null);
    const canSend = !sendDisabled && !streaming && String(value ?? '').trim().length > 0;

    return (
      <div
        className={cn(
          'rd-focus-ring bg-rd-sheet border border-rd-line-strong rounded-[18px] shadow-[var(--rd-shadow)]',
          compact && 'rounded-[14px]',
          className,
        )}
      >
        <textarea
          ref={(el) => {
            innerRef.current = el;
            if (typeof ref === 'function') ref(el);
            else if (ref) ref.current = el;
          }}
          value={value}
          placeholder={placeholder}
          onKeyDown={onKeyDown}
          aria-label={placeholder}
          className={cn(
            'w-full bg-transparent text-rd-ink placeholder:text-rd-muted resize-none outline-none',
            compact
              ? 'min-h-[44px] px-3.5 pt-3 pb-1 text-[13px] leading-6'
              : 'min-h-[58px] px-4.5 pt-4 pb-2 text-[15px] leading-6',
          )}
          {...props}
        />
        <div
          className={cn(
            'flex items-center gap-1.5',
            compact ? 'px-2.5 pb-2 pt-1' : 'px-3.5 pb-2.5 pt-2',
          )}
        >
          {scopeLabel && (
            <button
              type="button"
              onClick={onScopeClick}
              className="inline-flex items-center gap-1 h-[26px] px-2.5 rounded-full bg-rd-blue-soft text-rd-blue text-[11.5px] whitespace-nowrap hover:opacity-90 transition-opacity cursor-pointer"
            >
              <Layers size={12} />
              {scopeLabel}
            </button>
          )}
          {attachIcon && onAttach && (
            <button
              type="button"
              onClick={onAttach}
              aria-label={attachLabel || '添加来源'}
              title={attachLabel || '添加来源'}
              className={cn(
                'inline-flex items-center justify-center rounded-lg bg-rd-sheet border border-rd-line text-rd-ink-2 hover:bg-rd-hover hover:text-rd-ink transition-colors cursor-pointer flex-shrink-0',
                compact ? 'w-[26px] h-[26px]' : 'w-[28px] h-[28px]',
              )}
            >
              <Paperclip size={compact ? 12 : 13} />
            </button>
          )}
          {leading}
          <div className="ml-auto flex items-center">
            {streaming ? (
              <button
                type="button"
                onClick={onStop}
                aria-label="停止生成"
                className={cn(
                  'rounded-[10px] bg-rd-danger text-white grid place-items-center cursor-pointer hover:opacity-90 transition-opacity',
                  compact ? 'w-[29px] h-[29px] rounded-lg' : 'w-[34px] h-[34px]',
                )}
              >
                <Square size={compact ? 12 : 14} fill="currentColor" />
              </button>
            ) : (
              <button
                type="button"
                onClick={onSend}
                disabled={!canSend}
                aria-label="发送"
                title={!canSend ? sendDisabledReason : '发送（Enter）'}
                className={cn(
                  'rounded-[10px] grid place-items-center transition-colors cursor-pointer',
                  compact ? 'w-[29px] h-[29px] rounded-lg' : 'w-[34px] h-[34px]',
                  canSend
                    ? 'bg-rd-blue text-white hover:bg-rd-blue-dark'
                    : 'bg-rd-hover text-rd-muted cursor-not-allowed',
                )}
              >
                <ArrowUp size={compact ? 15 : 17} />
              </button>
            )}
          </div>
        </div>
      </div>
    );
  },
);

ResearchComposer.displayName = 'ResearchComposer';
export default ResearchComposer;

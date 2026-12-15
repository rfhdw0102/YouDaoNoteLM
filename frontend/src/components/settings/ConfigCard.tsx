import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { cn } from '../../utils/cn';

interface ConfigCardProps {
  icon: LucideIcon;
  title: string;
  /** 用途 */
  purpose?: string;
  /** 连接状态徽章 */
  status?: ReactNode;
  /** 第二行描述 */
  meta?: ReactNode;
  actions?: ReactNode;
  /** 编辑 / 展开内容 */
  children?: ReactNode;
  className?: string;
}

/** 配置卡：图标、名称、用途、状态、操作、可展开的编辑内容。 */
export default function ConfigCard({
  icon: Icon,
  title,
  purpose,
  status,
  meta,
  actions,
  children,
  className,
}: ConfigCardProps) {
  return (
    <div className={cn('bg-rd-sheet border border-rd-line rounded-[14px] shadow-[0_1px_2px_rgba(19,23,34,0.03)]', className)}>
      <div className="flex items-center gap-3 p-3.5">
        <span className="w-[38px] h-[38px] rounded-[11px] bg-rd-blue-soft text-rd-blue grid place-items-center flex-shrink-0">
          <Icon size={18} />
        </span>
        <div className="min-w-0 flex-1">
          <h3 className="text-[13.5px] font-semibold text-rd-ink flex items-center gap-1.5 flex-wrap">
            <span className="truncate">{title}</span>
            {status}
          </h3>
          {(purpose || meta) && (
            <p className="text-[11px] text-rd-muted mt-0.5 truncate">{meta ?? purpose}</p>
          )}
        </div>
        {actions && <div className="ml-auto flex items-center gap-1.5 flex-shrink-0">{actions}</div>}
      </div>
      {children && <div className="border-t border-rd-line p-3.5">{children}</div>}
    </div>
  );
}

import type { LucideIcon } from 'lucide-react';
import { cn } from '../../utils/cn';

export interface SettingsNavItem {
  key: string;
  label: string;
  icon: LucideIcon;
  hint?: string;
}

interface SettingsNavProps {
  items: SettingsNavItem[];
  active: string;
  onChange: (key: string) => void;
}

/** 设置左侧 230px 垂直导航。顺序与分类不删。 */
export default function SettingsNav({ items, active, onChange }: SettingsNavProps) {
  return (
    <aside className="bg-rd-rail border-r border-rd-line px-3.5 py-6" aria-label="设置分类">
      <h1 className="font-display text-[21px] tracking-[-0.02em] font-bold text-rd-ink mx-2 mb-4">设置</h1>
      <nav className="flex flex-col gap-[3px]">
        {items.map((item) => {
          const on = item.key === active;
          return (
            <button
              key={item.key}
              onClick={() => onChange(item.key)}
              aria-current={on ? 'page' : undefined}
              className={cn(
                'relative flex items-center gap-2.5 h-10 px-2.5 rounded-[9px] text-[12.5px] text-left cursor-pointer transition-colors duration-150',
                on
                  ? 'bg-rd-sheet text-rd-blue font-semibold shadow-[0_1px_4px_rgba(19,23,34,0.06)]'
                  : 'text-rd-ink-2 hover:bg-rd-sheet/60 hover:text-rd-ink',
              )}
            >
              <item.icon size={16} className="flex-shrink-0" />
              <span className="flex-1 truncate">{item.label}</span>
              {item.hint && <span className="text-[10px] text-rd-muted">{item.hint}</span>}
              {on && <span className="absolute -left-3.5 top-2.5 bottom-2.5 w-[3px] rounded-r-[3px] bg-rd-blue" />}
            </button>
          );
        })}
      </nav>
      <p className="mx-2 mt-6 pt-3.5 border-t border-rd-line text-[10.5px] leading-relaxed text-rd-muted">
        配置仅对当前账户生效。密钥会加密保存，不会在界面回显。
      </p>
    </aside>
  );
}

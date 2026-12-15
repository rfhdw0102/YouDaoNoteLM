import { cn } from '../../utils/cn';

interface CitationChipProps {
  /** 引用序号（从 1 开始） */
  index: number;
  /** 对应来源 id，用于证据架高亮 / 定位 */
  sourceId?: string;
  /** 来源标题，用于 aria-label */
  title?: string;
  active?: boolean;
  onHover?: (sourceId: string | undefined) => void;
  onFocus?: (sourceId: string | undefined) => void;
  onClick?: (sourceId: string | undefined) => void;
}

/**
 * 回答中的引用 chip。hover / focus 通知父级高亮证据架对应来源；
 * 点击定位来源。无稳定 sourceId 时只显示 chip，不伪造跳转。
 */
export default function CitationChip({
  index,
  sourceId,
  title,
  active,
  onHover,
  onFocus,
  onClick,
}: CitationChipProps) {
  return (
    <button
      type="button"
      aria-label={title ? `引用来源 ${index}：${title}` : `引用来源 ${index}`}
      data-source-id={sourceId}
      onMouseEnter={() => onHover?.(sourceId)}
      onMouseLeave={() => onHover?.(undefined)}
      onFocus={() => onFocus?.(sourceId)}
      onBlur={() => onFocus?.(undefined)}
      onClick={(e) => {
        e.stopPropagation();
        onClick?.(sourceId);
      }}
      className={cn(
        'inline-grid place-items-center min-w-[18px] h-[18px] px-1 rounded-[5px] font-mono text-[9.5px] font-semibold',
        'align-[1px] mx-0.5 transition-colors duration-150 cursor-pointer',
        active
          ? 'bg-rd-blue text-white'
          : 'bg-rd-blue-soft text-rd-blue hover:bg-rd-blue hover:text-white',
      )}
    >
      {index}
    </button>
  );
}

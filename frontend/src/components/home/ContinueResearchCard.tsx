import { MessageSquare, ChevronRight } from 'lucide-react';
import { spineColor } from '../../utils/spine';
import type { Notebook } from '../../types';

interface ContinueResearchCardProps {
  notebook: Notebook;
  onOpen: () => void;
}

/** 继续研究：最近笔记本快捷入口。 */
export default function ContinueResearchCard({ notebook, onOpen }: ContinueResearchCardProps) {
  const spine = spineColor(notebook.id);

  return (
    <button
      onClick={onOpen}
      className="flex items-center gap-3 bg-rd-sheet border border-rd-line rounded-[14px] px-[15px] py-[13px] text-left transition-[transform,border-color] duration-200 ease-out hover:-translate-y-0.5 hover:border-rd-blue/35 cursor-pointer"
    >
      <span
        className="w-[38px] h-[38px] rounded-[11px] grid place-items-center flex-shrink-0"
        style={{ backgroundColor: `color-mix(in srgb, ${spine} 12%, var(--color-rd-sheet))`, color: spine }}
      >
        <MessageSquare size={18} />
      </span>
      <span className="min-w-0 flex-1">
        <b className="block text-[13.5px] font-semibold text-rd-ink truncate">{notebook.name}</b>
      </span>
      <ChevronRight size={15} className="text-rd-muted flex-shrink-0" />
    </button>
  );
}

import { cn } from '../../utils/cn';

/** 列表骨架卡（reduced-motion 下静止）。 */
export default function SkeletonCard({ className }: { className?: string }) {
  return (
    <div className={cn('h-[146px] border border-rd-line rounded-[16px] p-[17px] bg-rd-sheet', className)} aria-hidden>
      <div className="rd-skeleton w-[34px] h-[34px] rounded-[10px] mb-3" />
      <div className="rd-skeleton h-2.5 mb-2 w-3/4" />
      <div className="rd-skeleton h-2.5 w-3/5" />
    </div>
  );
}

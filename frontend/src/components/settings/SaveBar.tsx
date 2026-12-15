import Button from '../ui/Button';

interface SaveBarProps {
  message?: string;
  saving?: boolean;
  onDiscard: () => void;
  onSave: () => void;
}

/** 设置底部未保存条：仅在有修改时出现。 */
export default function SaveBar({ message = '有未保存的修改', saving, onDiscard, onSave }: SaveBarProps) {
  return (
    <div
      role="region"
      aria-label="未保存的修改"
      className="absolute left-[230px] right-0 bottom-0 h-[58px] bg-rd-sheet/95 backdrop-blur-[10px] border-t border-rd-line flex items-center gap-2 px-8 z-[5]"
    >
      <span className="w-1.5 h-1.5 rounded-full bg-rd-warning" aria-hidden />
      <span className="text-xs text-rd-ink-2">{message}</span>
      <div className="ml-auto flex gap-2">
        <Button variant="ghost" size="sm" onClick={onDiscard} disabled={saving}>放弃</Button>
        <Button variant="primary" size="sm" onClick={onSave} loading={saving}>保存修改</Button>
      </div>
    </div>
  );
}

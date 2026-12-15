/**
 * 极小的跨面板事件桥：不进入 Zustand、不改变任何业务状态。
 * 工作台 ChatPanel 发出引用事件，SourcesPanel 接收并高亮 / 定位。
 */
export type EvidenceEvent =
  | { type: 'hover'; sourceId?: string }
  | { type: 'focus'; sourceId?: string }
  | { type: 'locate'; sourceId?: string };

type Listener = (event: EvidenceEvent) => void;
const listeners = new Set<Listener>();

export function emitEvidenceEvent(event: EvidenceEvent) {
  listeners.forEach((listener) => listener(event));
}

export function onEvidenceEvent(listener: Listener): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

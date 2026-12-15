/**
 * 笔记本书脊色：由 id 稳定哈希选择，仅用于身份标识（书脊 / 折角圆点），
 * 不用于主操作色。
 */
const SPINE_COLORS = ['#1A73E8', '#00897B', '#6E56CF', '#B06000'] as const;

export function spineColor(id: string): string {
  let hash = 0;
  for (let i = 0; i < id.length; i++) {
    hash = (hash * 31 + id.charCodeAt(i)) >>> 0;
  }
  return SPINE_COLORS[hash % SPINE_COLORS.length];
}

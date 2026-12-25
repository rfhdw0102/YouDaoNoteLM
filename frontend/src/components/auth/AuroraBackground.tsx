/**
 * 全页 Aurora 背景：三条 CSS 丝带仅改变 transform，blur 保持静态。
 * 装饰层不参与焦点与指针事件；生产环境遵循 prefers-reduced-motion。
 */
export default function AuroraBackground() {
  return (
    <div className="aurora-background pointer-events-none absolute inset-0 z-0 overflow-hidden" aria-hidden="true">
      <div className="aurora-ribbon aurora-ribbon-cyan" />
      <div className="aurora-ribbon aurora-ribbon-violet" />
      <div className="aurora-ribbon aurora-ribbon-pink" />
    </div>
  );
}

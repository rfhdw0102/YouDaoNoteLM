import { useState, useRef, useEffect, type ReactNode } from 'react';

interface ResizablePanelProps {
  children: ReactNode;
  defaultWidth?: number;
  minWidth?: number;
  maxWidth?: number;
  direction?: 'left' | 'right';
  gapPx?: number;
  className?: string;
}

export default function ResizablePanel({
  children,
  defaultWidth = 25,
  minWidth = 15,
  maxWidth = 40,
  direction = 'right',
  gapPx = 0,
  className = ''
}: ResizablePanelProps) {
  const [width, setWidth] = useState(defaultWidth);
  const [isResizing, setIsResizing] = useState(false);
  const panelRef = useRef<HTMLDivElement>(null);
  const startXRef = useRef(0);
  const startWidthRef = useRef(0);

  useEffect(() => {
    const handleMouseMove = (e: MouseEvent) => {
      if (!isResizing) return;

      const parent = panelRef.current?.parentElement;
      const ps = parent ? getComputedStyle(parent) : null;
      const contentWidth = parent && ps
        ? parent.clientWidth - parseFloat(ps.paddingLeft) - parseFloat(ps.paddingRight) - gapPx * 2
        : window.innerWidth;
      const usable = Math.max(1, contentWidth);

      const dx = e.clientX - startXRef.current;
      const newWidth = startWidthRef.current + (direction === 'right' ? 1 : -1) * (dx / usable) * 100;

      const clampedWidth = Math.min(Math.max(newWidth, minWidth), maxWidth);
      setWidth(clampedWidth);
    };

    const handleMouseUp = () => {
      setIsResizing(false);
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
    };

    if (isResizing) {
      document.addEventListener('mousemove', handleMouseMove);
      document.addEventListener('mouseup', handleMouseUp);
      document.body.style.cursor = 'col-resize';
      document.body.style.userSelect = 'none';
    }

    return () => {
      document.removeEventListener('mousemove', handleMouseMove);
      document.removeEventListener('mouseup', handleMouseUp);
    };
  }, [isResizing, direction, minWidth, maxWidth, gapPx]);

  const handleMouseDown = (e: React.MouseEvent) => {
    e.preventDefault();
    setIsResizing(true);
    startXRef.current = e.clientX;
    startWidthRef.current = width;
  };

  return (
    <div
      ref={panelRef}
      className={`relative flex-shrink-0 ${className}`}
      style={{ width: `calc((100% - ${gapPx * 2}px) * ${width / 100})` }}
    >
      {children}
      <div
        className={`absolute top-0 bottom-0 w-1 cursor-col-resize hover:bg-rd-blue/50 transition-colors z-10 ${
          direction === 'right' ? 'right-0' : 'left-0'
        }`}
        onMouseDown={handleMouseDown}
      />
    </div>
  );
}
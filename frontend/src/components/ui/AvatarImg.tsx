import { useState, useEffect } from 'react';

interface AvatarImgProps {
  src: string;
  alt?: string;
  className?: string;
  fallback: React.ReactNode;
  /** 加载超时（毫秒）：超时仍未完成则显示 fallback，避免头像区域长期空白。 */
  timeoutMs?: number;
}

type LoadStatus = 'loading' | 'loaded' | 'error';

/**
 * 头像图片组件，自动处理 MinIO 预签名 URL 过期后的图片加载失败，
 * 失败时显示 fallback 内容。对地址不可达导致请求长期挂起（不触发 onError）的情况，
 * 也通过超时切换到 fallback，保证占位区域不为空白。
 */
export default function AvatarImg({ src, alt = '', className, fallback, timeoutMs = 5000 }: AvatarImgProps) {
  const [state, setState] = useState<{ src: string; status: LoadStatus }>({ src, status: 'loading' });
  // 用 src 作为派生 key：src 变化时无需在 effect 中重置状态即可回到 loading。
  const status = state.src === src ? state.status : 'loading';

  // 仅在图片尚未加载完成/失败时计时；状态切换后清理旧计时器。
  useEffect(() => {
    if (status !== 'loading' || !src) return;
    const timer = setTimeout(() => setState({ src, status: 'error' }), timeoutMs);
    return () => clearTimeout(timer);
  }, [src, status, timeoutMs]);

  if (status === 'error') return <>{fallback}</>;

  return (
    <img
      src={src}
      alt={alt}
      className={className}
      onLoad={() => setState({ src, status: 'loaded' })}
      onError={() => setState({ src, status: 'error' })}
    />
  );
}

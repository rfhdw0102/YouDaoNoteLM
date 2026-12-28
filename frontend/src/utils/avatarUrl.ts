export function withAvatarCacheBust(url: string, now: number = Date.now()): string {
  if (!url.startsWith('/') || url.startsWith('//')) {
    return url;
  }

  const separator = url.includes('?') ? '&' : '?';
  return `${url}${separator}v=${now}`;
}

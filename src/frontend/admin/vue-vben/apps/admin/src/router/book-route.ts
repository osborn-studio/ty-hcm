// 待选或受限时不允许原有收藏地址越过后台规定的选账入口。
export function bookRoute(path: string, codes: string[], home?: string) {
  if (!codes.includes('hcm:books:enabled')) return;
  if (home !== '/app/books' && !codes.includes('hcm:books:required')) return;
  if (path !== '/app/books') return '/app/books';
}

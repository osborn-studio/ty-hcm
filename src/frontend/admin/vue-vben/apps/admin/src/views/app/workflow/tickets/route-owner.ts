// 外壳按完整地址各留一份页面，缓存里的旧页面也会收到地址变化。
import { getCurrentInstance } from 'vue';

// 返回的函数说明当前地址是不是归这一份页面。没有外壳时照常响应。
export function routeOwner(route: { fullPath: string }) {
  const key = getCurrentInstance()?.vnode.key;
  return () => typeof key !== 'string' || key === route.fullPath;
}

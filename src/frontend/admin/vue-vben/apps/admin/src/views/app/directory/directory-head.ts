// 页面标题写现在是什么情况：有几个、找到几个、还没有。
import type { Resource } from './model';

/** 拼标题要知道的几件事。 */
export interface HeadState {
  /** 没权限或读取失败的原因，正常为空。 */
  failure: string;
  /** 正在按名称搜索。 */
  filtered: boolean;
  /** 哪一类目录。 */
  kind: Resource;
  /** 正在读取。 */
  loading: boolean;
  /** 页面名，说不出数量时用。 */
  page: string;
  /** 数量，用来判断有没有。 */
  size: number;
  /** 服务端给的原始数量文字。 */
  total: string;
}

/** 没读到时只写页面名，不写成 0。 */
export function headline(
  state: HeadState,
  w: (key: string, values?: { n: string }) => string,
) {
  const { failure, filtered, kind, loading, page, size, total } = state;
  if (failure || (loading && size === 0)) return page;
  if (size === 0) return w(`${filtered ? 'miss' : 'empty'}.${kind}`);
  return w(`${filtered ? 'found' : 'head'}.${kind}`, { n: total });
}

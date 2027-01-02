// 登录后要回到的页面。只接受站内名单，名单外一律回首页。
const roots = ['app', 'hcm']; // 业务页面都在这两个目录下

// 路径只含字母、数字、下划线和连字符，写法受限后没有跳到站外的余地。
const pattern = new RegExp(
  String.raw`^/(?:${roots.join('|')})(?:/[\w-]+)+(?:\?[^\s\\#]*)?$`,
);

/** 读取地址里带来的页面。登录页的参数多编码了一次，先还原再核对。 */
export function returnPage(raw: unknown): string | undefined {
  if (typeof raw !== 'string') return;
  try {
    const page = decodeURIComponent(raw);
    return pattern.test(page) ? page : undefined;
  } catch {
    // 编码损坏的地址没有可用内容，按没有带页面处理。
    console.warn('[飞书登录] 要回到的页面无法识别');
    return undefined;
  }
}

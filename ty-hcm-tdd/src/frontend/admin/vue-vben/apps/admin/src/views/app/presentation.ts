// 组织展示文案独立于账套数据和浏览器区域设置。
const UNAVAILABLE = {
  'en-US': 'Temporarily unavailable',
  'zh-CN': '暂时无法读取',
} as const;

// 按语言返回统一的读取失败提示。
function unavailable(locale: string): string {
  return locale === 'zh-CN' ? UNAVAILABLE['zh-CN'] : UNAVAILABLE['en-US'];
}

// 严格解析 YYYY-MM-DD，并返回不受本地时区影响的 UTC 日界。
function parseDay(value: string): null | number {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(Date.UTC(year, month - 1, day));
  date.setUTCFullYear(year);
  // 回读年月日可排除闰日、月份和日号溢出。
  if (
    date.getUTCFullYear() !== year ||
    date.getUTCMonth() !== month - 1 ||
    date.getUTCDate() !== day
  ) {
    return null;
  }
  return date.getTime();
}

// 将含起日、不含首个失效日的业务期间转换为自然语言。
export function periodLabel(
  from: string,
  until: string | undefined,
  locale: string,
): string {
  const start = parseDay(from);
  if (start === null) return unavailable(locale);
  // 未提供失效日表示开放尾段。
  if (!until) {
    return locale === 'zh-CN' ? `自 ${from} 起长期有效` : `From ${from} onward`;
  }
  const end = parseDay(until);
  if (end === null || end <= start) return unavailable(locale);
  // 首个失效日前一日才是最后有效日。
  const lastDay = new Date(end);
  lastDay.setUTCDate(lastDay.getUTCDate() - 1);
  const label = lastDay.toISOString().slice(0, 10);
  return locale === 'zh-CN' ? `${from} 至 ${label}` : `${from} to ${label}`;
}

// 使用运行时的国际化时区名称，上海按业务习惯显示北京时间。
export function zoneLabel(zone: string, locale: string, day?: string): string {
  if (zone === 'Asia/Shanghai') {
    return locale === 'zh-CN' ? '北京时间' : 'Beijing Time';
  }
  try {
    // 按观察日取当地时区名称，跨夏令时不套用冬季名称。
    if (!zone) return unavailable(locale);
    const parts = new Intl.DateTimeFormat(locale, {
      timeZone: zone,
      timeZoneName: 'long',
    }).formatToParts(day ? new Date(`${day}T12:00:00Z`) : new Date());
    const label = parts.find((part) => part.type === 'timeZoneName')?.value;
    return label && label !== zone ? label : unavailable(locale);
  } catch {
    // 无效时区按读取失败处理，不向界面回显技术码。
    return unavailable(locale);
  }
}

// 按语言返回负责人未配置提示。
function notConfigured(locale: string): string {
  return locale === 'zh-CN' ? '未配置' : 'Not configured';
}

// 按可见性和读取状态展示负责人，不使用内部编号兜底。
export function ownerLabel(
  name: string | undefined,
  state: 'empty' | 'failed' | 'hidden' | 'ready',
  locale: string,
): string {
  if (state === 'hidden') return '';
  if (state === 'failed') return unavailable(locale);
  // 已获权但名称为空与明确空状态都显示未配置。
  if (state === 'empty' || !name) return notConfigured(locale);
  return name;
}

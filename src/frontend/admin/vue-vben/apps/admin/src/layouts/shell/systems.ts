// 三个系统之间只互相给链接。地址由运行环境提供，仓库里不写。
/** 另一个系统的名称和地址。 */
export interface SystemLink {
  /** 系统名。 */
  name: string;
  /** 完整地址。 */
  url: string;
}

/** 只接受加密地址，没配置或写错的不显示。 */
export function systemLinks(
  env: Record<string, unknown> = import.meta.env,
): SystemLink[] {
  const links = [
    { name: 'Osborn PA', url: env.VITE_APP_LINK_PA },
    { name: 'OS CRM', url: env.VITE_APP_LINK_CRM },
  ];
  return links.flatMap(({ name, url }) =>
    typeof url === 'string' && url.startsWith('https://')
      ? [{ name, url }]
      : [],
  );
}

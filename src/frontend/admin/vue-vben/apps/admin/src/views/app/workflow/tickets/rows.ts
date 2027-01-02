// 手机清单与电脑表格共用同一次读取，不另发一套请求。
import { ref, shallowRef } from 'vue';

// 一页的行和总数。
interface Reply<T> {
  items: T[]; // 本页获权的行
  total: number; // 符合条件的总数
}
// 表格给出的页码和每页条数。
interface Paging {
  page?: number; // 从 1 开始
  pageSize?: number; // 缺省 20
}
// 只用到表格的页码和重查。
interface Grid {
  grid: { getProxyInfo?: () => { pager: object } | null };
  query: () => unknown;
}

export function ticketRows<T>() {
  const rows = shallowRef<T[]>([]); // 本页
  const busy = ref(true); // 首次读到之前都算读取中
  const pages = shallowRef({ current: 1, size: 20, total: 0 }); // 手机翻页用
  let turnNo = 0; // 受理顺序

  // 包住表格的读取函数，只接受最后一次的结果。
  async function read(paging: Paging, load: () => Promise<Reply<T>>) {
    const id = ++turnNo;
    busy.value = true;
    const reply = await load();
    if (id !== turnNo) return reply;
    rows.value = reply.items;
    const { page: current = 1, pageSize: size = 20 } = paging;
    pages.value = { current, size, total: reply.total };
    busy.value = false;
    return reply;
  }

  // 失权或换账后立即清掉手机清单，迟到的回复也不再显示。
  function clear() {
    turnNo++;
    rows.value = [];
    pages.value = { ...pages.value, current: 1, total: 0 };
    busy.value = false;
  }

  // 手机翻页改的是表格自己的页码，快照和筛选沿用原来的读取。
  function turn(grid: Grid, page: number) {
    const pager = grid.grid.getProxyInfo?.()?.pager;
    if (!pager) return;
    Object.assign(pager, { currentPage: page });
    void grid.query();
  }
  return { busy, clear, pages, read, rows, turn };
}

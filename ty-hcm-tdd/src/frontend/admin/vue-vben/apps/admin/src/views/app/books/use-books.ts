// 账套页和工作台共用获权加载与失活清理，旧版本不会发送请求。
import {
  computed,
  type ComputedRef,
  onActivated,
  onBeforeUnmount,
  onDeactivated, // 失活后不保留候选
  onMounted,
  reactive,
  watch,
} from 'vue';

import { useAccessStore } from '@vben/stores';

import { listBooks, openBook } from '#/api/composables/books';
import { bookEpoch } from '#/stores/book-epoch';
import { reselectBook, switchBook } from '#/stores/switch-book';

// 选账与开账共用同一份登录上下文。
import { BookSession } from './book-session';

const api = {
  list: listBooks, // 查询候选
  select: switchBook, // 切换会话
  open: openBook, // 开立新账套
};

// 每个页面实例维护自己的请求票据，已失活的视图不再接纳消息。
export function useBooks(selectionPage = false) {
  const access = useAccessStore();
  const enabled = computed(() =>
    access.accessCodes.includes('hcm:books:enabled'),
  );
  // 待选时只有活动选账页读取候选，隐藏的顶部入口不能抢先自动提交。
  const readable = computed(
    () =>
      enabled.value &&
      (selectionPage || !access.accessCodes.includes('hcm:books:required')),
  );
  const history = bookEpoch.history();
  const session = reactive(new BookSession(api, () => readable.value, history));
  // 原范围失效时清除旧菜单，已经待选则继续显示候选。
  watch(
    () => session.expired,
    (expired) => {
      if (expired && !access.accessCodes.includes('hcm:books:required'))
        reselectBook();
    },
  );
  onMounted(() => session.load());
  bindSession(session, readable);
  return { enabled, session };
}

// 复用路由缓存时重新绑定最新的授权范围。
function bindSession(
  session: Pick<BookSession, 'load' | 'reset'>,
  enabled: ComputedRef<boolean>,
) {
  let inactive = false;
  // 缓存视图失活即清除，返回时必须重新读取。
  onDeactivated(() => {
    inactive = true;
    session.reset();
  });
  onActivated(() => {
    if (inactive) void session.load();
    inactive = false;
  });
  // 登录人所属权限改变时复核候选。
  watch(enabled, () => {
    if (!inactive) void session.load();
  });
  onBeforeUnmount(() => session.reset());
}

// 本人允许时的选择：能读哪几项、哪个账套、多长时间。
import type {
  hcmservicev1_AgentLoginDecision as Decision,
  hcmservicev1_AgentLoginView as LoginView,
} from '#/api/generated/hcm/admin/service/v1';

// 首批只有这四项，顺序就是页面上的顺序。
export const scopes = [
  'profile:self',
  'todo:self',
  'org:read',
  'position:read',
] as const;
const PROFILE = scopes[0]; // 只有这一项不看账套
export const dayChoices = [7, 30, 60, 90]; // 最长 90 天
const DEFAULT_DAYS = 30;

// 页面上的选择。
export interface Choice {
  bookId?: string; // 账套，只读本人资料时不用选
  days: number; // 多少天后到期
  scopes: string[]; // 勾选的项，按固定顺序
}

// 一行勾选项。
interface ScopeRow {
  disabled: boolean; // 还没选账套，或这个账套里没有权限
  scope: string;
}

/** 本人在这个账套里现在有的项。 */
function granted(view: LoginView, bookId: string | undefined) {
  if (!bookId) return [];
  return view.books?.find((book) => book.bookId === bookId)?.scopes ?? [];
}

/** 至少有一项能选的账套。一项都没有的选了也没用。 */
export function usableBooks(view: LoginView) {
  return (view.books ?? []).filter((book) =>
    scopes.some((scope) => scope !== PROFILE && book.scopes?.includes(scope)),
  );
}

/** 默认只勾本人资料。只有一个账套时先选好，另外三项仍由本人勾。 */
export function firstChoice(view: LoginView): Choice {
  const books = usableBooks(view);
  return {
    bookId: books.length === 1 ? books[0]?.bookId : undefined,
    days: DEFAULT_DAYS,
    scopes: view.profile ? [PROFILE] : [],
  };
}

/** 页面上列出哪几项。哪个账套里都没有的不列出。 */
export function scopeRows(view: LoginView, bookId?: string): ScopeRow[] {
  const somewhere = new Set(
    usableBooks(view).flatMap((book) => book.scopes ?? []),
  );
  const here = granted(view, bookId);
  // 本人资料不看账套，其余的有一个账套能读就列出来。
  return scopes
    .filter((scope) =>
      scope === PROFILE ? view.profile : somewhere.has(scope),
    )
    .map((scope) => ({
      disabled: scope !== PROFILE && !here.includes(scope),
      scope,
    }));
}

/** 勾选或取消一项，保持固定顺序，重试时内容才会相同。 */
export function toggleScope(choice: Choice, scope: string, on: boolean) {
  const picked = new Set(choice.scopes);
  if (on) picked.add(scope);
  else picked.delete(scope);
  return { ...choice, scopes: scopes.filter((item) => picked.has(item)) };
}

/** 换账套。新账套里没有的项取消，并告诉本人取消了哪几项。 */
export function changeBook(view: LoginView, choice: Choice, bookId: string) {
  const here = granted(view, bookId);
  const stays = new Set<string>([PROFILE, ...here]);
  return {
    choice: {
      ...choice,
      bookId,
      scopes: choice.scopes.filter((scope) => stays.has(scope)),
    },
    dropped: choice.scopes.filter((scope) => !stays.has(scope)),
  };
}

/** 有没有勾账套里的项。 */
function needsBook(choice: Choice) {
  return choice.scopes.some((scope) => scope !== PROFILE);
}

/** 能不能点「允许」。 */
export function allowable(choice: Choice) {
  return choice.scopes.length > 0 && (!needsBook(choice) || !!choice.bookId);
}

/** 整理成提交的内容。没有用到的项留空，不把多余的选择发出去。 */
export function decisionOf(
  userCode: string,
  decision: 'ALLOW' | 'DENY',
  choice: Choice,
): Omit<Decision, 'requestKey'> {
  const allow = decision === 'ALLOW';
  // 拒绝时不带选择，只读本人资料时不带账套。
  return {
    bookId: allow && needsBook(choice) ? choice.bookId : undefined,
    days: allow ? choice.days : undefined,
    decision,
    scopes: allow ? choice.scopes : undefined,
    userCode,
  };
}

/** 整理输入的短码。不完整时返回空，不发给服务器，免得算作输错一次。 */
export function normalCode(raw: string) {
  // 全角字母转成半角，空格和各种横线都去掉。
  const text = raw
    .normalize('NFKC')
    .toUpperCase()
    .replaceAll(/[\s\p{Pd}]/gu, '');
  if (!/^[A-Z]{8}$/.test(text)) return;
  return `${text.slice(0, 4)}-${text.slice(4)}`;
}

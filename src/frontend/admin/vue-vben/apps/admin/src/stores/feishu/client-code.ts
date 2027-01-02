// 在飞书客户端里取登录码。只有走飞书入口时才会加载飞书脚本。
import { FeishuStop } from './notice';

const scriptLimit = 10_000; // 脚本最多等 10 秒
const codeLimit = 60_000; // 本人可能要点同意，最多等 60 秒

// 飞书回调里的错误，只用错误号判断版本。
interface Failure {
  errno?: number;
}
// 飞书脚本提供的取码能力。两个接口的应用编号写法不同。
interface Access {
  appID?: string; // 新接口的应用编号
  appId?: string; // 旧接口的应用编号
  fail: (error: Failure) => void;
  scopeList?: string[]; // 申请的权限，这里始终为空
  success: (result: { code?: string }) => void;
}
// 飞书脚本在页面上留下的两个对象。
interface FeishuWindow {
  h5sdk?: { ready: (run: () => void) => void };
  tt?: Partial<
    Record<'requestAccess' | 'requestAuthCode', (input: Access) => void>
  >;
}

/** 读取飞书脚本留下的对象。 */
const host = () => window as unknown as FeishuWindow;

let pending: Promise<boolean> | undefined; // 正在加载，避免重复加标签

/** 限时等待。到时间没有结果就停下，不让页面一直转。 */
function within<T>(
  limit: number,
  reason: 'CODE_FAILED' | 'SCRIPT_FAILED',
  start: (done: (value: T) => void, stop: (error: FeishuStop) => void) => void,
) {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new FeishuStop(reason)), limit);
    // 先到的结果有效，并停掉计时。
    const settle =
      <V>(next: (value: V) => void) =>
      (value: V) => {
        clearTimeout(timer);
        next(value);
      };
    start(settle(resolve), settle(reject));
  });
}

/** 脚本地址在构建时配置。必须是 https，并且写明固定版本。 */
function address() {
  const url = String(import.meta.env.VITE_FEISHU_SDK_URL ?? '');
  if (!/^https:\/\/[^\s?#]+-\d+\.\d+\.\d+\.js$/.test(url)) {
    console.error('[飞书登录] 飞书脚本地址没有配置或不合要求');
    throw new FeishuStop('SCRIPT_FAILED');
  }
  return url;
}

/** 加一个脚本标签并等它就绪。 */
function addScript(url: string) {
  return within<boolean>(scriptLimit, 'SCRIPT_FAILED', (done, stop) => {
    const script = document.createElement('script');
    script.src = url;
    script.referrerPolicy = 'no-referrer';
    script.addEventListener('error', () => {
      console.error('[飞书登录] 飞书脚本加载失败');
      stop(new FeishuStop('SCRIPT_FAILED'));
    });
    // 加载到了但不在飞书里时，脚本不会留下可用的对象。
    script.addEventListener('load', () => {
      const { h5sdk, tt } = host();
      if (h5sdk && tt) h5sdk.ready(() => done(true));
      else stop(new FeishuStop('SCRIPT_FAILED'));
    });
    document.head.append(script);
  });
}

/** 加载飞书脚本。已经就绪时直接返回，失败后可以再试。 */
export async function loadSdk() {
  const { h5sdk, tt } = host();
  if (h5sdk && tt) return;
  pending ??= addScript(address()).finally(() => {
    pending = undefined;
  });
  await pending;
}

/** 旧版飞书没有新接口时使用。 */
function requestOld(appId: string) {
  const { requestAuthCode } = host().tt ?? {};
  if (!requestAuthCode) throw new FeishuStop('CLIENT_OLD');
  return within<string>(codeLimit, 'CODE_FAILED', (done, stop) => {
    requestAuthCode({
      appId,
      fail: () => stop(new FeishuStop('CODE_FAILED')),
      success: ({ code }) =>
        code ? done(code) : stop(new FeishuStop('CODE_FAILED')),
    });
  });
}

/** 取一次性登录码。不申请任何权限，只确认本人是谁。 */
export async function requestCode(appId: string): Promise<string> {
  const { requestAccess } = host().tt ?? {};
  if (!requestAccess) return requestOld(appId);
  const code = await within<string>(codeLimit, 'CODE_FAILED', (done, stop) => {
    requestAccess({
      appID: appId,
      // 103 表示客户端不支持新接口，用空值转到旧接口。
      fail: ({ errno }) =>
        errno === 103 ? done('') : stop(new FeishuStop('CODE_FAILED')),
      scopeList: [],
      success: ({ code }) =>
        code ? done(code) : stop(new FeishuStop('CODE_FAILED')),
    });
  });
  return code || requestOld(appId);
}

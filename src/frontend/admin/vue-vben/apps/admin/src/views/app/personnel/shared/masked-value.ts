// 点「查看」取回的完整内容只放在当前组件内存里，不进地址、不进浏览器存储。
import { ref } from 'vue';

import { personnelFailure } from '../../../../api/composables/personnel';
import { DetailAccess } from '../detail/access';
import { clearOnLeave } from './leave';

const SHOWN_FOR = 60_000; // 完整内容最多显示一分钟，到时自动遮住

// 显示期间定时核对权限，页面自己已经在核对时不用传。
export interface MaskedGuard {
  check: () => Promise<string | undefined>; // 当前权限版本
  version?: string; // 打开页面时的版本
}
interface Source {
  guard: () => MaskedGuard | undefined; // 显示期间的权限核对
  read: () => Promise<string>; // 先记录再返回的「查看」接口
}

// 遮住后的样子，没有后四位时不露出任何数字。
export function maskedText(tail?: string) {
  return tail ? `•••• ${tail}` : '••••••';
}

// 失败原因只分三种，不把接口原文交给页面。
function reason(error: unknown) {
  const code = personnelFailure(error);
  if (code === 409) return 'revealChanged';
  return code === 'network' ? 'revealNetwork' : 'revealFailed';
}

// 每个遮住的项目各有一份，互不影响。
class MaskedValue {
  private access?: DetailAccess; // 显示期间的权限核对
  private generation = 0; // 单次查看代次
  private timer?: ReturnType<typeof setTimeout>; // 到时自动遮住
  readonly busy = ref(false); // 正在读取
  readonly failure = ref(''); // 失败文案的词条
  readonly value = ref(''); // 完整内容，遮住时为空

  // 创建时就登记清场，不依赖页面记得调用。
  constructor(private source: Source) {
    clearOnLeave(() => this.clear());
  }

  // 显示后才开始核对，版本变化或无法确认都立即遮住。
  private show(value: string, version?: string) {
    const hide = () => this.clear();
    this.value.value = value;
    this.timer = setTimeout(hide, SHOWN_FOR);
    const guard = this.source.guard();
    if (!guard) return;
    this.access = new DetailAccess({
      check: guard.check,
      version,
      changed: hide,
      failed: hide,
    });
  }

  // 清掉内容并让在途的返回失效。
  clear() {
    this.generation++;
    clearTimeout(this.timer);
    this.access?.stop();
    this.access = undefined;
    this.value.value = '';
    this.failure.value = '';
    this.busy.value = false;
  }

  // 每次都重新请求，空内容按没有取到处理。
  async open() {
    if (this.busy.value) return;
    this.clear();
    const request = this.generation;
    const current = () => this.generation === request;
    this.busy.value = true;
    try {
      // 先记下当前权限版本，显示期间一变就遮住。
      const guard = this.source.guard();
      const version = guard?.version ?? (await guard?.check());
      const value = current() ? await this.source.read() : '';
      if (!current()) return;
      if (value) this.show(value, version);
      else this.failure.value = 'revealFailed';
    } catch (error) {
      if (current()) this.failure.value = reason(error);
    } finally {
      if (current()) this.busy.value = false;
    }
  }
}

// 供组件使用，生命周期跟随调用它的组件。
export function maskedValue(source: Source) {
  return new MaskedValue(source);
}

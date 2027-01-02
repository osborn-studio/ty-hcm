// 权限详情和待核授权共用的选账核对，切换或冲突期间不读取授权内容。
import { bookEpoch } from '#/stores/book-epoch';

/** 先核实本次登录和选择，未选定或正在切换时返回空值。 */
export function confirmedEpoch() {
  const epoch = bookEpoch.capture();
  if (
    epoch?.book &&
    !epoch.pending &&
    !epoch.conflict &&
    bookEpoch.current(epoch)
  )
    return epoch;
}
export type SelectedEpoch = NonNullable<ReturnType<typeof confirmedEpoch>>;

/** 同一登录内续期不算切换。重新选账后，即使选回原账套也不能沿用旧结果。 */
export function sameSelection(epoch: SelectedEpoch) {
  const now = confirmedEpoch();
  return now?.login === epoch.login && now.choice === epoch.choice;
}

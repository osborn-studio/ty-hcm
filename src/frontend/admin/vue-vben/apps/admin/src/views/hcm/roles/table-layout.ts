// 列表在电脑上每项一列，手机上一行写全一条，不用左右滑动。角色和账号两页共用。
import type { VxeGridProps } from '#/adapter/vxe-table';

/** 手机上只留一列，由页面的 card 插槽写名称、状态、说明和动作。 */
export function tableLayout<T>(
  phone: boolean,
  wide: VxeGridProps<T>['columns'],
  field: string,
) {
  const card: VxeGridProps<T>['columns'] = [
    { align: 'left', field, slots: { default: 'card' } },
  ];
  return {
    columns: phone ? card : wide,
    showHeader: !phone,
    // 表格级的省略会固定行高，手机上要关掉，内容才能完整显示。
    showOverflow: !phone,
  };
}

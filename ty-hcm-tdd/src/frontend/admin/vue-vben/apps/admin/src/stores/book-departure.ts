// 清码到文档切换之间的过渡标记：业务区不得因能力清空而重新挂载，整页重载后自然复位。
import { readonly, ref } from 'vue';

const leaving = ref(false);

// 页面只读：为真时账套入口保持开启，工作台不回到“无账套服务”的直接展示。
export const departing = readonly(leaving);

// 清码转选账、受限退出与退出登录在清理本地状态前置位。
export function depart() {
  leaving.value = true;
}

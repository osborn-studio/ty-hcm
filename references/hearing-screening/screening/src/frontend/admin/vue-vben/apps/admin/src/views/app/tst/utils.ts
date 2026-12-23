// TST 视图公共工具

// 错误文案提取已提升为跨模块公共工具(#/utils/biz-error),此处透传保持既有导入路径兼容
export { bizErrMsg } from '#/utils/biz-error';

// TST 类型/条目编码格式(大写字母开头,大写字母/数字/下划线,总长 2~50;与后端 ^[A-Z][A-Z0-9_]{1,49}$ 对齐)
export const TST_CODE_REGEX = /^[A-Z][A-Z0-9_]{1,49}$/;

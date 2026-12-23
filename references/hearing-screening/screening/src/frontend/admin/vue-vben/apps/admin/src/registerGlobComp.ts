import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  Checkbox,
  Col,
  Collapse,
  DatePicker,
  Descriptions,
  Divider,
  Dropdown,
  Empty,
  Form,
  Image,
  Input,
  InputNumber,
  Layout,
  Menu,
  Modal,
  Popconfirm,
  Radio,
  Result,
  Row,
  Select,
  Space,
  Spin,
  Statistic,
  Switch,
  Table,
  Tabs,
  Tag,
  Timeline,
  Tooltip,
  Tree,
  Upload,
} from 'ant-design-vue';

/**
 * 注册全局组件
 * @param app
 */
export function registerGlobComp(app: App) {
  app
    .use(Input)
    .use(InputNumber)
    .use(Button)
    .use(Layout)
    .use(Space)
    .use(Card)
    .use(Checkbox)
    .use(Switch)
    .use(Popconfirm)
    .use(Dropdown)
    .use(Empty)
    .use(Tag)
    .use(Tabs)
    .use(Divider)
    .use(Menu)
    .use(Select)
    .use(Table)
    .use(Tooltip)
    .use(Upload)
    .use(Tree)
    // 表单/模态框/描述列表/告警/加载 态组件（曾缺失 → <a-*> 未解析、内容内联到列表下方）
    .use(Form)
    .use(Modal)
    .use(Descriptions)
    .use(Alert)
    .use(Spin)
    // 折叠面板（设备文件解析结果：耳镜类默认折叠）
    .use(Collapse)
    // 栅格 / 日期选择（听筛活动模块 a-row/a-col/a-date-picker 曾未注册 → 控制台告警并静默渲染为空）
    // 注意：Empty 已在上方注册，重复 use 会触发 Vue "Plugin has already been applied" 告警
    .use(Row)
    .use(Col)
    .use(DatePicker)
    // 统计数值组件（医生端工作台统计卡片）
    .use(Statistic)
    // 时间线（回访历史）/ 单选框（回访意愿选择）
    .use(Timeline)
    .use(Radio)
    // 结果页（医生端 audiometry/oae/otoscopy/speech/result 五页的「受试者不存在」空态）
    // 与图片预览（医生端结果页耳镜图片）——二者此前均漏注册，
    // 表现为控制台刷 Failed to resolve component 且该处静默渲染为空白。
    .use(Result)
    .use(Image);
}

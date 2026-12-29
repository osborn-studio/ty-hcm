import type { App } from 'vue';

import {
  Alert,
  Button,
  Card,
  Checkbox,
  DatePicker,
  Descriptions,
  Divider,
  Dropdown,
  Empty,
  Form,
  Input,
  Layout,
  List,
  Menu,
  Modal,
  Pagination,
  Popconfirm,
  Radio,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tabs,
  Tag,
  Tree,
} from 'ant-design-vue';

/**
 * 注册全局组件
 * @param app
 */
export function registerGlobComp(app: App) {
  app
    .use(Input)
    .use(Button)
    .use(Layout)
    .use(Space)
    .use(Card)
    .use(Switch)
    .use(Popconfirm)
    .use(Dropdown)
    .use(Tag)
    .use(Tabs)
    .use(Divider)
    .use(Menu)
    .use(Select)
    .use(Tree);
  registerFormAndData(app);
}

// 按组件安装插件，同时注册表单项、日期范围和选择组等子组件。
function registerFormAndData(app: App) {
  app
    .use(Alert)
    .use(Checkbox)
    .use(DatePicker)
    .use(Descriptions)
    .use(Empty)
    .use(Form)
    .use(List)
    .use(Modal)
    .use(Pagination)
    .use(Radio)
    .use(Spin)
    .use(Table);
}

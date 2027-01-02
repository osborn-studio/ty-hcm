// 图标随页面打包，不让员工的浏览器访问公开的图标服务。
import { _api, addCollection } from '@iconify/vue';

import { packed } from './packed';

// 取图一律当场拒绝，没有打包的图标显示为空，不再去网上取。
_api.setAPIModule('', {
  prepare: (provider, prefix, icons) => [
    { icons, prefix, provider, type: 'icons' },
  ],
  send: (_host, _params, callback) => callback('abort', 404),
});
packed.forEach((set) => addCollection(set));

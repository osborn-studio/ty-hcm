# Holo 平台通用模块

复用自 Holo 平台 中的通用组织、身份、权限和前端组件。

MIT License

Copyright (c) 2023 Bobo

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.


## 随附第三方文件

下列许可仅适用于相应的第三方内容。它们不为本项目的业务代码、文档、客户数据或商标授予许可。原文件标头和上方 Holo 署名均保留。

### Google API Protobuf 定义

[annotations.proto](backend/api/third_party/google/api/annotations.proto) 和 [http.proto](backend/api/third_party/google/api/http.proto) 保留各自的 Google 版权声明，适用 [Apache License 2.0 全文](licenses/Google-API-Apache-2.0.txt)。两份文件分别与 [go-kratos v2.9.2 中的 annotations.proto](https://github.com/go-kratos/kratos/blob/b9fab9a5a5ab76268bafaebc68eefcd558c20119/third_party/google/api/annotations.proto) 和 [http.proto](https://github.com/go-kratos/kratos/blob/b9fab9a5a5ab76268bafaebc68eefcd558c20119/third_party/google/api/http.proto) 逐字节一致，未修改。Google 的 [API 定义仓库](https://github.com/googleapis/googleapis/blob/d4a9d154833094f4e365c3a8f194a2bf165d7480/LICENSE) 另有更新，本文以所附文件及其原始标头为准。

### Vben Admin

[Vue Vben Admin v5.4.8](https://github.com/vbenjs/vue-vben-admin/blob/c8dd9bbf0bbde359febf4cec34c00ea783809f42/LICENSE) 的 [原始 MIT 许可及版权声明](licenses/Vben-MIT.txt) 适用于 frontend/admin/vue-vben 下取自该版本的框架、工具包和相应衍生部分，包括 internal、packages 及应用中复用的框架部分。该目录现有的 LICENSE 保留原 Holo 版权说明。项目增补内容及其他第三方素材分别按各自权利归属处理。

### Ant Design Vue 图标

[antdv-logo.svg](frontend/admin/vue-vben/packages/icons/src/svg/icons/antdv-logo.svg) 对应 [Ant Design Vue 4.2.6 原始图标](https://github.com/vueComponent/ant-design-vue/blob/4a37016f4e3f829838b2e2b3cd128af220d67be8/site/src/assets/logo.svg)，随附该版本的 [MIT 许可及版权声明](licenses/Ant-Design-Vue-MIT.txt)。标识和商标归各自权利人所有。软件许可不表示商标授权或官方背书。

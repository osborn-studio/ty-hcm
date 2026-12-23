// Package assets 应用内嵌静态资产。
// 当前仅承载报告 PDF 渲染所需的中文字体(计划 805779 任务 0001);
// 字体为 Noto Sans SC(可变字重 TTF),OFL-1.1 许可,允许随应用再分发,许可证见 fonts/OFL.txt。
package assets

import _ "embed"

// NotoSansSCFont 报告 PDF 渲染内嵌中文字体字节(RD-04:纯 Go 渲染 + TTF 内嵌,杜绝乱码)。
//
//go:embed fonts/NotoSansSC.ttf
var NotoSansSCFont []byte

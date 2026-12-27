// 本机识别配置只在启动时提供，未装配、停用或进程异常均沿用人工核实路径。
package service

import (
	"context"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perocr"
)

// paddleReader 限于公司服务器的私有套接字目录。
type paddleReader struct {
	dir string // 由部署方独占，不来自业务请求
}

// PaddleOCR 模型、字典、推理库与后处理改变时必须一并更新此版本。
func PaddleOCR(dir string, enabled bool) LocalRecognition {
	return LocalRecognition{Enabled: enabled, Reader: paddleReader{dir}, Version: "PP-OCRv5-mobile.e6f4fa85.ed152b8b.ort1.23.2.v3", Timeout: perocr.Timeout}
}

// recognizeLocal 不向识别进程传入员工填写内容。
func (r paddleReader) recognizeLocal(ctx context.Context, field per.PhotoField, body []byte) (per.Observation, error) {
	got, err := perocr.Read(ctx, r.dir, string(field), body)
	if err != nil {
		return per.Observation{Unavailable: true}, errRecognition
	}
	// 只在持卡人项接受保留标记，质量告警始终优先。
	if field == per.CardHolder && !got.Obscured {
		switch got.Text {
		case "UNPRINTED":
			return per.Observation{NoName: true}, nil
		case "CHECK_PRINT":
			return per.Observation{}, nil
		}
	}
	return per.Observation{Text: got.Text, Obscured: got.Obscured}, nil
}

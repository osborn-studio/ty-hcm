// 通过真实程序检查拒绝清单在两个标准流中的输出边界。
package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestMaintConversionRejectOutput 错把合成号码填进定位字段时，回执只可给出序号和固定原因。
func TestMaintConversionRejectOutput(t *testing.T) {
	dsn := os.Getenv("PLAT_MAINT_CLI_DSN")
	if dsn == "" || os.Getenv("PLAT_MAINT_CLI_RESET") != "1" {
		t.Skip("需显式提供独立 plat_dev 测试连接并允许重置")
	}
	checkCLITarget(t, dsn)
	runner := cliRunner{dsn: dsn, bin: buildCLIBinary(t)}
	s := newCLIG1(t, runner)
	item, _ := s.seed(t, fileSeed{rowID: 84, fileID: 27, revisionID: 101, slot: "PER_a", raw: []byte("synthetic-output")})
	in, env := s.transfer(t, "000000000000000001", item, item, item)
	// 第一件校验通过，第二件缺日期，第三件原文已改、签名失效。
	in.Items[1].Conversion.Piece.Due = ""
	in.Items[1].Conversion.Piece.Kind = "000000000000000002"
	in.Items[2].Conversion.Piece.Field = "0000000000000000003"
	in.Items[2].Conversion.Piece.Row = 999999999999999999
	assertRejectOutput(t, s.run(t, runner, in, env))
}

// expectedRejectOutput 独立限定允许回显的字段，防止回执类型将来增加原文定位。
type expectedRejectOutput struct {
	Rejected []struct {
		Position int    `json:"position"` // 原清单序号，从一开始。
		Reason   string `json:"reason"`   // 固定原因。
	} `json:"rejected"` // 仅列被拒件。
}

// assertRejectOutput 不把实际输出复制到失败日志，逐项核对排序、字段及原因。
func assertRejectOutput(t *testing.T, result cliResult) {
	t.Helper()
	for _, fake := range []string{"000000000000000001", "000000000000000002", "0000000000000000003", "999999999999999999"} {
		if strings.Contains(result.stdout, fake) || strings.Contains(result.stderr, fake) {
			t.Error("拒绝输出含合成号码")
		}
	}
	// 只允许一个完整的拒绝对象，不兼容额外字段或尾随输出。
	var receipt expectedRejectOutput
	decoder := json.NewDecoder(strings.NewReader(result.stdout))
	decoder.DisallowUnknownFields()
	if result.err == nil || !json.Valid([]byte(result.stdout)) || decoder.Decode(&receipt) != nil || len(receipt.Rejected) != 2 ||
		receipt.Rejected[0].Position != 2 || receipt.Rejected[0].Reason != "DUE" ||
		receipt.Rejected[1].Position != 3 || receipt.Rejected[1].Reason != "SIGNATURE" {
		t.Fatal("拒绝回执字段、序号或固定原因不符")
	}
}

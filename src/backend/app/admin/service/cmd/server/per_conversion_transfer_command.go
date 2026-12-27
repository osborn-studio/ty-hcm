// 按已签逐件清单迁出旧附件，签名私钥不进在线服务，重复运行安全续做。
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/migrations"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// signedConversionInput 是签发方提供的单件签章清单，不含公钥或私钥字段。
type signedConversionInput struct {
	Conversion conversionInput `json:"conversion"` // 已核准清单原文。
	Signature  string          `json:"signature"`  // 对原清单的 Base64 签名。
}

// conversionInput 序列化后必须与签发原文逐字节一致。
type conversionInput struct {
	Database string     `json:"database"`       // 目标库。
	Schema   string     `json:"schema"`         // 目标模式。
	Expires  int64      `json:"expires,string"` // 许可截止秒。
	Fence    fenceInput `json:"fence"`          // 冻结窗口围栏。
	Piece    pieceInput `json:"piece"`          // 已签的逐件归属。
}

// pieceInput 只包含审计清单和原件定位，不含资料原文。
type pieceInput struct {
	Tenant  int64  `json:"tenant,string"`  // 企业。
	Book    int64  `json:"book,string"`    // 来源账套。
	Person  int64  `json:"person,string"`  // 已核人员。
	Subject string `json:"subject"`        // 核准人员键。
	Company string `json:"company"`        // 归属公司。
	Kind    string `json:"kind"`           // 原对象类别。
	Row     int64  `json:"row,string"`     // 原记录号。
	Field   string `json:"field"`          // 原用途。
	Edition int64  `json:"edition,string"` // 已核版本。
	Command int64  `json:"command,string"` // 迁出指令。
	File    int64  `json:"file,string"`    // 原文件。
	Version string `json:"version"`        // 文件版本。
	Digest  string `json:"digest"`         // 原签发摘要。
	Proof   string `json:"proof"`          // 核准依据。
	Due     string `json:"due"`            // 不延长的到期时刻。
}

// conversionTransferInput 是一次受控迁出命令的完整围栏和清单。
type conversionTransferInput struct {
	Username   string                  `json:"username"`      // 平台登录名。
	BookID     int64                   `json:"bookId,string"` // 待核选账。
	RequestKey string                  `json:"requestKey"`    // 本轮请求号。
	Items      []signedConversionInput `json:"items"`         // 逐件已签清单。
}

// conversionItemReceipt 只回报清单定位和结果，不暴露原件内容。
type conversionItemReceipt struct {
	Tenant  int64  `json:"tenant,string"`  // 企业。
	Kind    string `json:"kind"`           // 原对象类别。
	Row     int64  `json:"row,string"`     // 原记录号。
	Field   string `json:"field"`          // 原用途。
	Edition int64  `json:"edition,string"` // 已核版本。
	Command int64  `json:"command,string"` // 迁出指令。
	Status  string `json:"status"`         // PLANNED 或 VERIFIED。
}

// conversionReject 只列出被拒清单项的安全定位和原因分类。
type conversionReject struct {
	Kind    string `json:"kind"`           // 原对象类别。
	Row     int64  `json:"row,string"`     // 原记录号。
	Field   string `json:"field"`          // 原用途。
	Edition int64  `json:"edition,string"` // 已核版本。
	Command int64  `json:"command,string"` // 迁出指令。
	Reason  string `json:"reason"`         // 固定原因分类。
}

// conversionTransferReceipt 是本次清单的最小化回执。
type conversionTransferReceipt struct {
	RequestKey string                  `json:"requestKey"`         // 原请求号。
	Executed   bool                    `json:"executed"`           // 是否已进入写路径。
	Items      []conversionItemReceipt `json:"items"`              // 逐件结果。
	Rejected   []conversionReject      `json:"rejected,omitempty"` // 被拒清单项。
}

// conversionCheckEnv 汇总清单预检所需的上下文、操作人、密钥和部署公钥。
type conversionCheckEnv struct {
	ctx    context.Context     // 命令上下文。
	db     *localdb.Database   // 启动连接池。
	actor  maintActor          // 已核操作人。
	keys   *data.PersonnelKeys // 私有密钥设施。
	public ed25519.PublicKey   // 部署方登记的签发公钥。
}

// preparedConversion 绑定本次核验后的清单、签名公钥和密封设施。
type preparedConversion struct {
	Conversion migrations.PERConversion // 已核清单。
	Approval   migrations.PERApproval   // 仅含公钥和签名，不含私钥。
}

// transferCall 汇总读取、核验和返回迁出回执的调用上下文。
type transferCall struct {
	ctx   context.Context         // 命令上下文。
	db    *localdb.Database       // 启动连接池。
	io    maintIO                 // 输出和受控环境。
	in    conversionTransferInput // 已校验的清单输入。
	actor maintActor              // 已核操作人。
	items []preparedConversion    // 已核清单。
}

// conversionExecution 是一次显式执行的清单上下文。
type conversionExecution struct {
	ctx        context.Context         // 命令上下文。
	db         *localdb.Database       // 启动连接池。
	actor      maintActor              // 已核操作人。
	requestKey string                  // 本轮请求号。
	items      []preparedConversion    // 已核清单。
	receipts   []conversionItemReceipt // 回执中的逐件结果。
}

// operator 提取平台身份条件。
func (in conversionTransferInput) operator() maintOperator {
	return maintOperator{Username: in.Username, BookID: in.BookID, RequestKey: in.RequestKey}
}

// valid 要求至少一件清单和受控请求号，上限避免一次处理无限清单。
func (in conversionTransferInput) valid() bool {
	return maintRequestKey(in.RequestKey) && in.Username != "" && in.BookID > 0 && len(in.Items) > 0 && len(in.Items) <= 1000
}

// toConversion 构造与原签发结构完全一致的清单值。
func (in conversionInput) toConversion() (migrations.PERConversion, error) {
	due, err := time.Parse(time.RFC3339Nano, in.Piece.Due)
	if err != nil || in.Database == "" || in.Schema == "" || in.Expires <= 0 {
		return migrations.PERConversion{}, errMaintInput
	}
	p := migrations.PERPiece{Tenant: in.Piece.Tenant, Book: in.Piece.Book, Person: in.Piece.Person, Subject: in.Piece.Subject,
		Company: in.Piece.Company, Kind: in.Piece.Kind, Row: in.Piece.Row, Field: in.Piece.Field, Edition: in.Piece.Edition,
		Command: in.Piece.Command, File: in.Piece.File, Version: in.Piece.Version, Digest: in.Piece.Digest, Proof: in.Piece.Proof, Due: due}
	return migrations.PERConversion{Database: in.Database, Schema: in.Schema, Fence: in.Fence.toFence(), Piece: p, Expires: in.Expires}, nil
}

// conversionTransfer 正式入口执行已签清单后退出，不监听端口。
func conversionTransfer(ctx context.Context, db *localdb.Database) error {
	return runConversionTransfer(ctx, db, maintStdio())
}

// runConversionTransfer 先核身份、部署签发公钥和全部清单，再按显式开关执行。
func runConversionTransfer(ctx context.Context, db *localdb.Database, io maintIO) error {
	log.Print("【人事-转换迁出】请求={}")
	in, err := readTransferInput(db, io)
	if err != nil {
		return errMaintInput
	}
	actor, err := maintLogin(ctx, db.Client, in.operator(), io)
	if err != nil {
		return errMaintAuth
	}
	// 部署公钥或密钥设施不齐即停办，清单预检失败整单列出被拒件。
	env, err := prepareTransfer(ctx, db, actor, io)
	if err != nil {
		return err
	}
	items, rejects := checkConversions(in.Items, env)
	if len(rejects) > 0 {
		return rejectTransfer(io.Out, in.RequestKey, items, rejects)
	}
	return transferCall{ctx: ctx, db: db, io: io, in: in, actor: actor, items: items}.run()
}

// run 按显式开关决定只回报计划或执行已核清单。
func (c transferCall) run() error {
	receipt := conversionTransferReceipt{RequestKey: c.in.RequestKey, Executed: maintExecute(c.io.Env), Items: conversionReceipts(c.items)}
	// 未显式执行开关时只回报计划，不进入任何写事务。
	if !receipt.Executed {
		return writeMaintJSON(c.io.Out, receipt)
	}
	run := conversionExecution{ctx: c.ctx, db: c.db, actor: c.actor, requestKey: c.in.RequestKey, items: c.items, receipts: receipt.Items}
	if run.execute() != nil {
		return errMaintGate
	}
	return writeMaintJSON(c.io.Out, receipt)
}

// readTransferInput 读取并校验私有迁出清单，不连接数据库。
func readTransferInput(db *localdb.Database, io maintIO) (conversionTransferInput, error) {
	var in conversionTransferInput
	if db == nil || readMaintJSON(io.Env("PLAT_PER_TRANSFER_FILE"), &in) != nil || !in.valid() {
		return in, errMaintInput
	}
	return in, nil
}

// prepareTransfer 读取部署配置中的签发公钥和私有密钥设施。
func prepareTransfer(ctx context.Context, db *localdb.Database, actor maintActor, io maintIO) (conversionCheckEnv, error) {
	public, err := maintSignKey(io.Env)
	if err != nil {
		return conversionCheckEnv{}, errMaintGate
	}
	keys, err := loadMaintKeys(io.Env("PLAT_PER_KEYS_FILE"))
	if err != nil {
		return conversionCheckEnv{}, errMaintGate
	}
	return conversionCheckEnv{ctx: ctx, db: db, actor: actor, keys: keys, public: public}, nil
}

// checkConversions 逐件核对清单签名、结构、库内来源、期限和已有映射。
func checkConversions(raw []signedConversionInput, env conversionCheckEnv) ([]preparedConversion, []conversionReject) {
	out := make([]preparedConversion, 0, len(raw))
	var rejects []conversionReject
	for _, item := range raw {
		prepared, reason := env.check(item)
		// 库内来源或已有映射不符时同样拒绝该件并保留安全定位。
		if reason == "" && prepared.Conversion.Piece.Validate(env.ctx, env.db.MaintenanceSQL()) != nil {
			reason = "SOURCE"
		}
		if reason != "" {
			rejects = append(rejects, rejectItem(item, reason))
			continue
		}
		out = append(out, prepared)
	}
	return out, rejects
}

// rejectItem 只复制清单定位并附固定原因分类，不回显签名或正文。
func rejectItem(raw signedConversionInput, reason string) conversionReject {
	p := raw.Conversion.Piece
	return conversionReject{Kind: p.Kind, Row: p.Row, Field: p.Field, Edition: p.Edition, Command: p.Command, Reason: reason}
}

// rejectTransfer 回执逐项列出被拒件，整单不进入任何写路径。
func rejectTransfer(out io.Writer, request string, items []preparedConversion, rejects []conversionReject) error {
	receipt := conversionTransferReceipt{RequestKey: request, Items: conversionReceipts(items), Rejected: rejects}
	if writeMaintJSON(out, receipt) != nil {
		return errMaintOutput
	}
	return errMaintGate
}

// check 核对单件结构、企业、部署公钥签名和当前用途密钥。
func (env conversionCheckEnv) check(raw signedConversionInput) (preparedConversion, string) {
	conv, reason := conversionPiece(raw)
	if reason != "" {
		return preparedConversion{}, reason
	}
	// 企业范围必须与登录企业一致，签名只接受部署登记的签发公钥。
	if conv.Piece.Tenant != env.actor.TenantID {
		return preparedConversion{}, "TENANT"
	}
	return env.accept(raw, conv)
}

// conversionPiece 解析清单并区分缺少到期日与其他格式错误。
func conversionPiece(raw signedConversionInput) (migrations.PERConversion, string) {
	if raw.Conversion.Piece.Due == "" {
		return migrations.PERConversion{}, "DUE"
	}
	conv, err := raw.Conversion.toConversion()
	if err != nil {
		return migrations.PERConversion{}, "INVALID"
	}
	return conv, ""
}

// accept 用部署公钥核对签章并绑定当前用途密钥，不读取清单中的公钥。
func (env conversionCheckEnv) accept(raw signedConversionInput, conv migrations.PERConversion) (preparedConversion, string) {
	if !maintVerifySignature(conv, env.public, raw.Signature) {
		return preparedConversion{}, "SIGNATURE"
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(raw.Signature)
	if err != nil {
		return preparedConversion{}, "SIGNATURE"
	}
	vault := env.keys.Reader(conv.Piece.Tenant, conv.Piece.Field, 0)
	if vault == nil {
		return preparedConversion{}, "KEY"
	}
	return preparedConversion{Conversion: conv, Approval: migrations.PERApproval{Public: env.public, Signature: signature, Vault: vault}}, ""
}

// decodeMaintKey 严格解码固定长度的公钥或签名，不接受未规范编码。
func decodeMaintKey(raw string, size int) ([]byte, error) {
	body, err := base64.StdEncoding.Strict().DecodeString(raw)
	if err != nil || len(body) != size {
		return nil, errMaintGate
	}
	return body, nil
}

// maintVerifySignature 与既有 Transfer 使用同一原始消息和验签算法。
func maintVerifySignature(conv migrations.PERConversion, public []byte, signature string) bool {
	body, err := json.Marshal(conv)
	if err != nil {
		return false
	}
	plainSig, err := base64.StdEncoding.Strict().DecodeString(signature)
	if err != nil || len(public) != ed25519.PublicKeySize {
		return false
	}
	return ed25519.Verify(public, body, plainSig)
}

// loadMaintKeys 只读取库外私有密钥文件，错误不回传路径或内容。
func loadMaintKeys(path string) (*data.PersonnelKeys, error) {
	if path == "" {
		return nil, errMaintGate
	}
	keys, err := data.LoadPersonnelKeys(path)
	if err != nil || keys == nil {
		return nil, errMaintGate
	}
	return keys, nil
}

// conversionReceipts 生成未执行时的计划回执。
func conversionReceipts(items []preparedConversion) []conversionItemReceipt {
	out := make([]conversionItemReceipt, 0, len(items))
	for _, item := range items {
		out = append(out, itemReceipt(item.Conversion, "PLANNED"))
	}
	return out
}

// itemReceipt 只取清单定位字段。
func itemReceipt(conv migrations.PERConversion, status string) conversionItemReceipt {
	p := conv.Piece
	return conversionItemReceipt{Tenant: p.Tenant, Kind: p.Kind, Row: p.Row, Field: p.Field, Edition: p.Edition, Command: p.Command, Status: status}
}

// execute 逐件调用既有 Transfer，中断后重跑由原映射安全续做。
func (x conversionExecution) execute() error {
	for i, item := range x.items {
		if item.Conversion.Transfer(x.ctx, x.db.MaintenanceSQL(), item.Approval) != nil {
			return errMaintGate
		}
		x.receipts[i].Status = "VERIFIED"
		// 每件完成后登记不含原文的历史。
		if x.record(item.Conversion) != nil {
			return errMaintGate
		}
	}
	return nil
}

// record 记录单件迁出结果，只含清单标识和计数。
func (x conversionExecution) record(conv migrations.PERConversion) error {
	p := conv.Piece
	ev := maintEvent{TenantID: p.Tenant, BookID: x.actor.BookID, RequestKey: x.requestKey, Action: "PER_CONVERSION_TRANSFER",
		ObjectKey: "per-conversion/" + p.Kind + "/" + strconv.FormatInt(p.Row, 10), Outcome: "COMPLETED", Actor: x.actor,
		Details: maintEventDetails{BindingID: x.actor.BindingID, Kind: p.Kind, Row: p.Row, Edition: p.Edition, Command: p.Command}}
	return recordMaintEvent(x.ctx, x.db.Client, ev)
}

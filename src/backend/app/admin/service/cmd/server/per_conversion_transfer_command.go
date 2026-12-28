// 按已签逐件清单迁出旧附件，签名私钥不进在线服务，重复运行安全续做。
package main

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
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
	Position int    `json:"position"` // 原清单序号，从一开始。
	Reason   string `json:"reason"`   // 固定原因分类。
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
	ctx     context.Context         // 命令上下文。
	db      *localdb.Database       // 启动连接池。
	io      maintIO                 // 输出和受控环境。
	in      conversionTransferInput // 已校验的清单输入。
	actor   maintActor              // 已核操作人。
	items   []preparedConversion    // 已核清单。
	digest  string                  // 本请求内容摘要。
	history maintRequestLog         // 同请求已有请求级历史。
}

// conversionExecution 是一次显式执行的清单上下文。
type conversionExecution struct {
	ctx           context.Context         // 命令上下文。
	db            *localdb.Database       // 启动连接池。
	actor         maintActor              // 已核操作人。
	requestKey    string                  // 本轮请求号。
	items         []preparedConversion    // 已核清单。
	receipts      []conversionItemReceipt // 回执中的逐件结果。
	digest        string                  // 本请求内容摘要。
	history       maintRequestLog         // 同请求已有请求级历史。
	startedID     int64                   // 请求开始事件编号。
	startedDetail maintEventDetails       // 请求开始摘要。
	done          map[string]bool         // 已登记完成的清单件。
	processed     int                     // 本请求累计完成件数。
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

// runConversionTransfer 核对登录后在请求锁内决定回放原结果或核验并执行清单。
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
	digest, err := maintDigest(in)
	if err != nil {
		return err
	}
	// 同一请求号在事务锁内串行，并发重跑只处理和登记一次。
	call := transferCall{ctx: ctx, db: db, io: io, in: in, actor: actor, digest: digest}
	return call.locked()
}

// request 固定迁出请求的企业、账套和请求号，供加锁和读取请求级历史共用。
func (c transferCall) request() maintRequestScope {
	return maintRequestScope{TenantID: c.actor.TenantID, BookID: c.actor.BookID,
		Action: maintConversionRequestAction, RequestKey: c.in.RequestKey}
}

// locked 在请求事务锁内回放已完成结果，或预检清单后执行并登记历史。
func (c transferCall) locked() error {
	lock, err := lockMaintRequest(c.ctx, c.db, c.request())
	if err != nil {
		return err
	}
	defer cleanup.Finish(lock.Rollback)
	// 同请求号换了内容在此直接拒绝，不触碰旧源或密钥设施。
	history, err := loadMaintRequest(c.ctx, c.db.Client, c.request(), c.digest)
	if err != nil {
		return err
	}
	c.history = history
	// 同请求同内容已完成时只回原结果，不再读取或推进数据。
	if history.completed() != nil {
		return c.replayed(lock)
	}
	return c.committed(lock)
}

// replayed 回写原完成回执后提交锁事务。
func (c transferCall) replayed(lock *sql.Tx) error {
	if err := writeMaintJSON(c.io.Out, conversionReplayReceipt(c.in)); err != nil {
		return err
	}
	return lock.Commit()
}

// committed 预检清单后执行或只回报计划；被拒整单列明原因，锁事务随返回回滚。
func (c transferCall) committed(lock *sql.Tx) error {
	// 部署公钥或密钥设施不齐即停办，清单预检失败整单列出被拒件。
	env, err := prepareTransfer(c.ctx, c.db, c.actor, c.io)
	if err != nil {
		return err
	}
	items, rejects := checkConversions(c.in.Items, env)
	// 预检被拒时回执逐项列出原因，整单不进入任何写路径。
	if len(rejects) > 0 {
		return rejectTransfer(c.io.Out, rejects)
	}
	c.items = items
	return c.settled(lock)
}

// settled 按显式开关执行已核清单或只回报计划，成功后提交锁事务。
func (c transferCall) settled(lock *sql.Tx) error {
	receipt, err := c.run()
	if err != nil {
		return err
	}
	// 提交即释放锁，此后同号重跑只回放原结果。
	if err = lock.Commit(); err != nil {
		return errMaintGate
	}
	return writeMaintJSON(c.io.Out, receipt)
}

// conversionReplayReceipt 按原清单重建已完成回执，不再读取或推进数据。
func conversionReplayReceipt(in conversionTransferInput) conversionTransferReceipt {
	items := make([]conversionItemReceipt, 0, len(in.Items))
	for _, raw := range in.Items {
		p := raw.Conversion.Piece
		items = append(items, conversionItemReceipt{Tenant: p.Tenant, Kind: p.Kind, Row: p.Row, Field: p.Field,
			Edition: p.Edition, Command: p.Command, Status: "VERIFIED"})
	}
	return conversionTransferReceipt{RequestKey: in.RequestKey, Executed: true, Items: items}
}

// run 按显式开关决定只回报计划或执行已核清单，返回待输出的回执。
func (c transferCall) run() (conversionTransferReceipt, error) {
	receipt := conversionTransferReceipt{RequestKey: c.in.RequestKey, Executed: maintExecute(c.io.Env), Items: conversionReceipts(c.items)}
	// 未显式执行开关时只回报计划，不进入任何写事务。
	if !receipt.Executed {
		return receipt, nil
	}
	run := conversionExecution{ctx: c.ctx, db: c.db, actor: c.actor, requestKey: c.in.RequestKey, items: c.items,
		receipts: receipt.Items, digest: c.digest, history: c.history}
	if run.prepare() != nil || run.execute() != nil || run.finish() != nil {
		return conversionTransferReceipt{}, errMaintGate
	}
	return receipt, nil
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

// archiveMapKey 与库内映射唯一键一致，期限、核准依据和归属不参与区分。
type archiveMapKey struct {
	tenant, row, edition int64  // 企业、来源行、版本
	kind, field          string // 来源种类和用途
}

// mapping 只从签章、窗口和来源均已通过校验的件提取来源映射。
func (v preparedConversion) mapping() archiveMapKey {
	p := v.Conversion.Piece
	return archiveMapKey{tenant: p.Tenant, kind: p.Kind, row: p.Row, field: p.Field, edition: p.Edition}
}

// checkConversions 逐件预检后按唯一键查重复，任何重复都拒绝整组，不由首件决定保留期限。
func checkConversions(raw []signedConversionInput, env conversionCheckEnv) ([]preparedConversion, []conversionReject) {
	items := make([]preparedConversion, len(raw))
	reasons := make([]string, len(raw))
	first := make(map[archiveMapKey]int)
	for i, item := range raw {
		items[i], reasons[i] = env.preflight(item)
		if reasons[i] != "" {
			continue
		}
		// 先记录全部命中位置，按输入顺序输出，不能让未签发项影响有效件的分类。
		key := items[i].mapping()
		if j, ok := first[key]; ok {
			reasons[j], reasons[i] = "SOURCE", "SOURCE"
		} else {
			first[key] = i
		}
	}
	return checkedConversions(items, reasons)
}

// preflight 预演和执行共用写前校验，逐件实写时仍在安装锁内重核。
func (env conversionCheckEnv) preflight(item signedConversionInput) (preparedConversion, string) {
	prepared, reason := env.check(item)
	if reason != "" {
		return prepared, reason
	}
	if prepared.Conversion.CheckWindow(env.ctx, env.db.MaintenanceSQL()) != nil {
		return prepared, "WINDOW"
	}
	if prepared.Conversion.Piece.Validate(env.ctx, env.db.MaintenanceSQL()) != nil {
		return prepared, "SOURCE"
	}
	return prepared, ""
}

// checkedConversions 拒绝时只交回序号和固定原因，不放行其余件单独迁出。
func checkedConversions(items []preparedConversion, reasons []string) ([]preparedConversion, []conversionReject) {
	var rejects []conversionReject
	for i, reason := range reasons {
		if reason != "" {
			rejects = append(rejects, conversionReject{Position: i + 1, Reason: reason})
		}
	}
	if len(rejects) > 0 {
		return nil, rejects
	}
	return items, nil
}

// rejectTransfer 拒绝时只返回序号和固定原因，排除请求号、清单定位和其余件的明细。
func rejectTransfer(out io.Writer, rejects []conversionReject) error {
	receipt := struct {
		Rejected []conversionReject `json:"rejected"` // 本次未通过预检的件。
	}{Rejected: rejects}
	if writeMaintJSON(out, receipt) != nil {
		return errMaintOutput
	}
	return errMaintGate
}

// check 核对单件结构、企业、账套、部署公钥签名和当前用途密钥。
func (env conversionCheckEnv) check(raw signedConversionInput) (preparedConversion, string) {
	conv, reason := conversionPiece(raw)
	if reason != "" {
		return preparedConversion{}, reason
	}
	// 企业范围必须与登录企业一致，签名只接受部署登记的签发公钥。
	if conv.Piece.Tenant != env.actor.TenantID {
		return preparedConversion{}, "TENANT"
	}
	// 清单来源账套必须与登录选账一致，否则历史会记在错误的账套下。
	if conv.Piece.Book != env.actor.BookID {
		return preparedConversion{}, "BOOK"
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

// prepare 读取已完成分件并创建或复用请求开始历史。
func (x *conversionExecution) prepare() error {
	done, err := x.existingDone()
	if err != nil {
		return err
	}
	// 续跑时已完成件数取自分件历史，不依赖开始事件里的旧进度。
	x.done, x.processed = done, x.doneCount()
	detail := maintEventDetails{BindingID: x.actor.BindingID, RequestDigest: x.digest, Pending: len(x.items), Processed: x.processed}
	// 已有开始事件即沿用其编号和摘要，累计进度写回同一行。
	if row := x.history.started(); row != nil {
		prior, err := maintDetailsOf(row)
		if err != nil {
			return err
		}
		x.startedID, x.startedDetail = row.ID, prior
		return nil
	}
	id, err := createMaintEvent(x.ctx, x.db.Client, x.event(maintConversionRequestAction, maintConversionRequestObject, "STARTED", detail))
	if err != nil {
		return err
	}
	x.startedID, x.startedDetail = id, detail
	return nil
}

// existingDone 按当前请求摘要读取已完成分件，换内容的分件历史直接拒绝。
func (x *conversionExecution) existingDone() (map[string]bool, error) {
	rows, err := maintEventsByRequest(x.ctx, x.db.Client, maintRequestScope{TenantID: x.actor.TenantID, BookID: x.actor.BookID,
		Action: maintConversionTransferAction, RequestKey: x.requestKey})
	if err != nil {
		return nil, err
	}
	done := map[string]bool{}
	for _, row := range rows {
		detail, err := maintDetailsOf(row)
		if err != nil || detail.RequestDigest != "" && detail.RequestDigest != x.digest {
			return nil, errMaintGate
		}
		done[row.ObjectKey] = true
	}
	return done, nil
}

// doneCount 统计当前清单中已经登记完成的分件数量。
func (x *conversionExecution) doneCount() int {
	count := 0
	for _, item := range x.items {
		if x.done[conversionObjectKey(item.Conversion.Piece)] {
			count++
		}
	}
	return count
}

// execute 跳过已完成分件，逐件迁出并登记本请求累计进度。
func (x *conversionExecution) execute() error {
	for i, item := range x.items {
		key := conversionObjectKey(item.Conversion.Piece)
		if x.done[key] {
			x.receipts[i].Status = "VERIFIED"
			continue
		}
		if item.Conversion.Transfer(x.ctx, x.db.MaintenanceSQL(), item.Approval) != nil {
			x.saveProgress()
			return errMaintGate
		}
		x.receipts[i].Status = "VERIFIED"
		// 每件完成后登记不含原文的分件历史。
		if x.record(item.Conversion) != nil {
			x.saveProgress()
			return errMaintGate
		}
		x.processed++
	}
	return nil
}

// saveProgress 批中失败时把已处理数量写回开始历史，供续跑累计。
func (x *conversionExecution) saveProgress() {
	detail := x.startedDetail
	detail.Processed = x.processed
	_ = updateMaintEventDetails(x.ctx, x.db.Client, x.startedID, detail)
}

// finish 更新请求累计进度并登记完成历史。
func (x *conversionExecution) finish() error {
	progress := x.startedDetail
	progress.Processed = x.processed
	if updateMaintEventDetails(x.ctx, x.db.Client, x.startedID, progress) != nil {
		return errMaintGate
	}
	detail := maintEventDetails{BindingID: x.actor.BindingID, RequestDigest: x.digest, Pending: len(x.items), Processed: x.processed}
	return recordMaintEvent(x.ctx, x.db.Client, x.event(maintConversionRequestAction, maintConversionRequestObject, "COMPLETED", detail))
}

// event 组装当前请求或分件的一条最小化历史。
func (x conversionExecution) event(action, object, outcome string, detail maintEventDetails) maintEvent {
	return maintEvent{TenantID: x.actor.TenantID, BookID: x.actor.BookID, RequestKey: x.requestKey, Action: action,
		ObjectKey: object, Outcome: outcome, Actor: x.actor, Details: detail}
}

// conversionObjectKey 同一记录按字段和版本分别登记历史，防止清单件互相覆盖。
func conversionObjectKey(p migrations.PERPiece) string {
	return "per-conversion/" + p.Kind + "/" + strconv.FormatInt(p.Row, 10) + "/" + p.Field + "/" + strconv.FormatInt(p.Edition, 10)
}

// record 记录单件迁出结果，只含清单标识和请求摘要。
func (x conversionExecution) record(conv migrations.PERConversion) error {
	p := conv.Piece
	detail := maintEventDetails{BindingID: x.actor.BindingID, RequestDigest: x.digest, Kind: p.Kind, Row: p.Row,
		Field: p.Field, Edition: p.Edition, Command: p.Command}
	return recordMaintEvent(x.ctx, x.db.Client, x.event(maintConversionTransferAction, conversionObjectKey(p), "COMPLETED", detail))
}

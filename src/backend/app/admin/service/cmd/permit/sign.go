// 签发在保管私钥的电脑上执行，不连接数据库。先列清楚，再由签发人逐字确认。
package main

import (
	"bufio"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	// 许可的格式和校验只用迁移包里的，不另写一套。
	"go-wind-admin/app/admin/service/internal/data/migrations"
)

// maxLife 许可最长有效一小时，签早了就重签，不能放宽。
const maxLife = time.Hour

var (
	errLifetime = errors.New("有效期只能是 1 到 60 分钟，过期的许可要重新签")
	errConfirm  = errors.New("没有确认，没有签发")
	errSign     = errors.New("签出的许可没有通过正式校验，没有签发")
)

// request 是一次签发的全部输入，都来自文件和参数。
type request struct {
	manifest  manifest           // 目标库清单
	rehearsal rehearsal          // 演练结果
	key       ed25519.PrivateKey // 签名私钥，只在内存里
	life      time.Duration      // 有效期
}

// sign 读取材料，列出要签的内容，确认后才输出许可。
func (c command) sign(args []string) error {
	r, err := readRequest(args)
	if err != nil {
		return err
	}
	p, err := plan(r.manifest, r.rehearsal, time.Now().Add(r.life))
	if err != nil {
		return err
	}
	// 许可本身只进标准输出，说明和确认都走另一路。
	if err = c.confirm(p, r); err != nil {
		return err
	}
	raw, err := sign(p, r.key)
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintln(c.out, raw); err != nil {
		return errOutput
	}
	return nil
}

// options 是签发命令的参数，只有文件路径和分钟数。
type options struct {
	inventory string // 清单文件
	rehearsal string // 演练结果文件
	key       string // 私钥文件，权限必须是 600
	minutes   int    // 有效分钟数，1 到 60
}

// parseOptions 私钥不能写在参数或环境变量里，所以没有对应的参数，多余的一律拒绝。
func parseOptions(args []string) (options, error) {
	var o options
	set := flag.NewFlagSet("sign", flag.ContinueOnError)
	set.StringVar(&o.inventory, "inventory", "", "清单文件")
	set.StringVar(&o.rehearsal, "rehearsal", "", "演练结果文件")
	set.StringVar(&o.key, "key", "", "私钥文件")
	set.IntVar(&o.minutes, "minutes", 30, "有效分钟数")
	// 三个文件缺一不可。
	if parse(set, args) != nil || o.inventory == "" || o.rehearsal == "" || o.key == "" {
		return o, errUsage
	}
	// 先限定范围再换算，避免很大的数溢出后变成合法值。
	if o.minutes < 1 || o.minutes > int(maxLife/time.Minute) {
		return o, errLifetime
	}
	return o, nil
}

// readRequest 按参数读出三份文件，任何一份不合规都不往下走。
func readRequest(args []string) (request, error) {
	o, err := parseOptions(args)
	if err != nil {
		return request{}, err
	}
	r := request{life: time.Duration(o.minutes) * time.Minute}
	// 两份记录先看格式，内容是否对得上由 plan 判断。
	if readRecord(o.inventory, &r.manifest) != nil || readRecord(o.rehearsal, &r.rehearsal) != nil {
		return request{}, errRecord
	}
	r.key, err = readKey(o.key)
	return r, err
}

// confirm 列出全部要签的内容，签发人必须原样输入库名和版本。
func (c command) confirm(p migrations.PERPermit, r request) error {
	phrase := "确认签发 " + p.Database + " " + p.Fence.Version
	if _, err := fmt.Fprint(c.tip, describe(p, r), "\n同意就原样输入「", phrase, "」，其他输入都不签：\n"); err != nil {
		return errOutput
	}
	// 只读一行。读到结尾或内容不同都算没有确认。
	line, err := bufio.NewReader(io.LimitReader(c.in, 1024)).ReadString('\n')
	if err != nil || strings.TrimSpace(line) != phrase {
		return errConfirm
	}
	return nil
}

// describe 用人能看懂的话写明许可绑定的每一项。
func describe(p migrations.PERPermit, r request) string {
	s, _ := r.manifest.next()
	// 没有标记的库要明显写出来，它可能不是部署库。
	mark := r.manifest.Mark
	if mark == "" {
		mark = "没有设置"
	}
	lines := []string{"请核对要签的内容", "",
		"安装步骤：" + s.title,
		"数据库：" + p.Database,
		"环境标记：" + mark,
		"模式：" + p.Schema,
		"安装账号：" + p.Fence.Installer,
		"停用账号：" + strings.Join(p.Fence.Retired, "、"),
		"已有企业：没有",
	}
	// 结构和时限另成一组，最后写明签发人要承担的确认。
	lines = append(lines, describeProof(p, r)...)
	lines = append(lines, "", "签发也表示你已确认：没有旧程序在写这个库，也不会自动重启。")
	return strings.Join(lines, "\n") + "\n"
}

// describeProof 指纹和公钥写全，方便逐字核对。数据库小版本不同只提示，由签发人判断。
func describeProof(p migrations.PERPermit, r request) []string {
	created := p.Created
	if created == p.Before.Fingerprint {
		created = "与现在相同，这一步不建表"
	}
	// 时间按签发机的时区显示，带上时差。
	until := time.Unix(p.Expires, 0).Format("2006-01-02 15:04:05 -07:00")
	return []string{
		"现在的结构：" + p.Before.Fingerprint,
		"建表后的结构：" + created,
		"装完的结构：" + p.Installed,
		"数据库版本：目标 " + serverVersion(r.manifest.Server) + "，演练 " + serverVersion(r.rehearsal.Server),
		"清点时间：" + r.manifest.TakenAt.Local().Format("2006-01-02 15:04:05 -07:00"),
		fmt.Sprintf("过期时间：%s（%d 分钟）", until, int(r.life/time.Minute)),
		"签名公钥：" + base64.StdEncoding.EncodeToString(r.key.Public().(ed25519.PublicKey)),
	}
}

// serverVersion 把 170012 写成 17.12。
func serverVersion(number int) string { return fmt.Sprintf("%d.%d", number/10000, number%10000) }

// sign 只签没过期、最长一小时的许可，签完用正式校验再读一遍。
func sign(p migrations.PERPermit, key ed25519.PrivateKey) (string, error) {
	left := time.Until(time.Unix(p.Expires, 0))
	if left <= 0 || left > maxLife {
		return "", errLifetime
	}
	raw, err := encode(p, key)
	if err != nil {
		return "", err
	}
	// 格式和规则以安装时的校验为准，这里不另写一套。
	if _, err = migrations.ReadPERPermit(raw, base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey))); err != nil {
		return "", errSign
	}
	return raw, nil
}

// encode 按安装程序要求的格式拼出许可：内容和签名各自编码，中间一个点。
func encode(p migrations.PERPermit, key ed25519.PrivateKey) (string, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return "", errSign
	}
	// 签名覆盖编码前的原始字节。
	enc := base64.StdEncoding.EncodeToString
	return enc(data) + "." + enc(ed25519.Sign(key, data)), nil
}

// 防重复提交的编号。没有收到结果时用同一个编号再试，服务器只办一次。

/** 每个页面各建一份。同样的内容给同一个编号，内容变了就换新的。 */
export function requestKeys() {
  let last: { content: string; key: string } | undefined; // 上一次提交
  /** 按提交的内容取编号。 */
  function keyOf(input: object) {
    const content = JSON.stringify(input);
    // 同一个编号配不同内容会被服务器拒绝。
    if (last?.content !== content) last = { content, key: crypto.randomUUID() };
    return last.key;
  }
  /** 作废当前编号。服务器说编号和内容对不上时，再用它只会一直被拒绝。 */
  function renew() {
    last = undefined;
  }
  return { keyOf, renew };
}

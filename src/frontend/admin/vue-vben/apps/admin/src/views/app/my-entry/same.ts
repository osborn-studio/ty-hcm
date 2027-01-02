// 本人填的和后台存的是不是同一个内容。
// 后台保存时会给手机号补区号、去掉卡号里的空格、把证件号末位改成大写，写法变了内容没变。

// 国际区号的位数是固定的，照开头几位就能认出来。
const region =
  /^(?:1|7|2[07]|3[0-469]|4[013-9]|5[1-8]|6[0-6]|8[1246]|9[0-58]|\d{3})/;

// 去掉不影响内容的写法。
function plain(key: string, value = '') {
  if (key === 'phone' || key === 'bank.number')
    return value.replaceAll(/[\s()+-]/g, '');
  const text = value.trim();
  return key === 'identity.number' ? text.toUpperCase() : text;
}

/** 已存的内容和填写的内容是否一样。 */
export function sameEntry(key: string, saved?: string, typed?: string) {
  const [old, now] = [plain(key, saved), plain(key, typed)];
  if (old === now) return true;
  // 已存的手机号带区号时，再和不带区号的写法比一次。
  return (
    key === 'phone' &&
    /^\+/.test(saved ?? '') &&
    old.replace(region, '') === now
  );
}

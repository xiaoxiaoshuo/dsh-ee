// 表单按万 token 输入，接口按整 token 读写。按字符串换算以避免舍入误差。
export function parseQuotaWan(value: string): number {
  const text = value.trim();
  if (!/^\d+(?:\.\d{1,4})?$/.test(text)) return NaN;
  const [whole, fraction = ""] = text.split(".");
  const tokens = Number(whole + fraction.padEnd(4, "0"));
  return Number.isSafeInteger(tokens) ? tokens : NaN;
}

export function formatQuotaWan(tokens: number): string {
  const digits = String(tokens).padStart(5, "0");
  const fraction = digits.slice(-4).replace(/0+$/, "");
  return digits.slice(0, -4) + (fraction ? "." + fraction : "");
}

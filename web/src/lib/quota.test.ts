import { test } from "node:test";
import assert from "node:assert/strict";
import { formatQuotaWan, parseQuotaWan } from "./quota.ts";

test("新员工默认月额度按万输入，精确到单个 token", () => {
  assert.equal(formatQuotaWan(1_000_000), "100");
  assert.equal(parseQuotaWan(" 100 "), 1_000_000);
  assert.equal(parseQuotaWan("0.0001"), 1);
  assert.equal(parseQuotaWan("12.3456"), 123456);
  for (const tokens of [0, 1, 10, 9999, 10000, 10001, 1000000, Number.MAX_SAFE_INTEGER]) {
    assert.equal(parseQuotaWan(formatQuotaWan(tokens)), tokens);
  }
});

test("新员工额度不接受空白、负数、零头 token、指数及不安全的整数", () => {
  for (const s of ["", " ", "-1", "0.00001", "1e3", "1.2.3", "Infinity", "900719925474.0992"]) {
    assert.ok(Number.isNaN(parseQuotaWan(s)), s);
  }
});

import assert from "node:assert/strict";
import fs from "node:fs";

// Windows reports the read-only attribute, not POSIX group/other permissions.
// Check actual accessibility there and keep the full mode assertion on Unix.
export function assertFileMode(file: string, expected: number, message = "文件权限应符合当前操作系统的规则") {
  const stat = fs.statSync(file);
  if (process.platform === "win32") {
    assert.equal(stat.isDirectory(), expected === 0o700, message);
    fs.accessSync(file, fs.constants.R_OK | fs.constants.W_OK);
    assert.equal(stat.mode & 0o600, expected & 0o600, message);
    return;
  }
  assert.equal(stat.mode & 0o777, expected, message);
}

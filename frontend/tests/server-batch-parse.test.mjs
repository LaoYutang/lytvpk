import assert from "node:assert/strict";
import test from "node:test";
import { parseServerBatch } from "../src/js/features/servers/batch-parse.js";

test("批量添加按首个中英文逗号拆分地址和名称，保留原始行号与名称内的逗号", () => {
  const result = parseServerBatch(
    " \r\n 192.0.2.1 , 一服，简单, 合作 \r\n\r\n Example-2.COM:00080， 二服, 困难 \r localhost:， \n127.0.0.1",
  );
  assert.deepEqual(result, {
    servers: [
      { line: 2, address: "192.0.2.1:27015", name: "一服，简单, 合作" },
      { line: 4, address: "Example-2.COM:80", name: "二服, 困难" },
      { line: 5, address: "localhost:27015", name: "" },
      { line: 6, address: "127.0.0.1:27015", name: "" },
    ],
    errors: [],
    duplicateCount: 0,
  });
});

test("按标准地址忽略大小写去重，保留本批首行和空名称，不合并不同端口", () => {
  const result = parseServerBatch(
    "example.com\n\nEXAMPLE.com:27016, 新服\nexample.COM:027016, 重名\nEXAMPLE.COM:27015, 补名",
  );
  assert.deepEqual(result.servers, [
    { line: 1, address: "example.com:27015", name: "" },
    { line: 3, address: "EXAMPLE.com:27016", name: "新服" },
  ]);
  assert.equal(result.duplicateCount, 2);
  assert.deepEqual(result.errors, []);
});

test("IPv6 默认端口、方括号端口及区域标识符沿用现有标准化规则", () => {
  const result = parseServerBatch(
    "2001:db8::1\n[2001:DB8::1]:27015\n[::1]:65535, 环回\nfe80::1%eth-0.1\n[fe80::1%12]:1",
  );
  assert.deepEqual(result.servers.map(({ address }) => address), [
    "[2001:db8::1]:27015", "[::1]:65535", "[fe80::1%eth-0.1]:27015", "[fe80::1%12]:1",
  ]);
  assert.equal(result.duplicateCount, 1);
  assert.deepEqual(result.errors, []);
});

test("有错误时不返回任何可提交的记录，列出所有错误行，重复地址也要检查名称", () => {
  const result = parseServerBatch("\n,无地址\n192.0.2.2:0\nlocalhost, 好服\nlocalhost:27015\nlocalhost,坏\t名");
  assert.deepEqual(result.servers, []);
  assert.equal(result.duplicateCount, 1);
  assert.deepEqual(result.errors.map(({ line }) => line), [2, 3, 6]);
  assert.match(result.errors[0].reason, /地址/u);
  assert.match(result.errors[1].reason, /端口/u);
  assert.match(result.errors[2].reason, /名称/u);
});

test("拒绝命令、链接、JSON、普通文字和格式错误的地址或名称", () => {
  const invalid = [
    "connect 127.0.0.1", "connect:example.com", "steam://connect/127.0.0.1",
    "lytvpk://favoriteServer/test/example.com", "https://example.com", "example.com;quit",
    "example.com password", '{"address":"example.com"}', '["example.com"]', '"example.com"',
    "普通文字", "hello", "名称,example.com", "localhost,坏\t名称", "example.com,控\u0000制",
    "256.0.0.1", "192.168.01.1", "1.2.3", "1.2.3.4.5", "1..3.4",
    "-bad.example", "bad-.example", "bad_host.com", "example.a", "example.12", "中文.com",
    "K.example", "a..com", "a".repeat(64) + ".com", ("a".repeat(63) + ".").repeat(4) + "com",
    "localhost:65536", "localhost:-1", "localhost:abc", "[::1", "::1:27015", "[127.0.0.1]",
    "fe80::1%", "fe80::1%eth@0", "[fe80::1%eth0%1]", "[::1]:0",
  ];
  const result = parseServerBatch(invalid.join("\n"));
  assert.deepEqual(result.servers, []);
  assert.equal(result.errors.length, invalid.length);
  assert.ok(result.errors.every(({ line, reason }, index) => line === index + 1 && reason));
});

test("空白输入无记录", () => {
  assert.deepEqual(parseServerBatch("\t \r\n  \n"), {
    servers: [], errors: [], duplicateCount: 0,
  });
});

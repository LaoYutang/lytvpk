import { normalizeServerAddress } from "./address.js";

// 直连可以接收控制台命令和单个主机名。批量粘贴只接受明确的地址。
function normalizeBatchAddress(input) {
  const address = normalizeServerAddress(input);
  if (address.startsWith("[")) return address; // 已校验 IPv6 和区域标识符

  const host = address.slice(0, address.lastIndexOf(":"));
  if (host.toLowerCase() === "localhost") return address;

  const labels = host.split(".");
  if (/^[0-9.]+$/u.test(host)) {
    if (labels.length !== 4 || labels.some((part) =>
      !/^(?:0|[1-9][0-9]{0,2})$/u.test(part) || Number(part) > 255
    )) {
      throw new Error("IPv4 地址无效");
    }
    return address;
  }

  if (
    host.length > 253 ||
    labels.length < 2 ||
    !/^[A-Za-z]{2,}$/u.test(labels.at(-1)) ||
    labels.some((label) => !/^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/u.test(label))
  ) {
    throw new Error("请输入 IP、含点的域名或 localhost");
  }
  return address;
}

// 先校验所有非空行并按地址去重，已有收藏及空名称的编号由后端锁内处理。
export function parseServerBatch(text) {
  const seen = new Set();
  const servers = [];
  const errors = [];
  let duplicateCount = 0;

  for (const [index, raw] of String(text ?? "").split(/\r\n?|\n/u).entries()) {
    const value = raw.trim();
    if (!value) continue;

    const line = index + 1;
    const separator = value.search(/[,，]/u);
    const input = separator < 0 ? value : value.slice(0, separator).trim();
    const name = separator < 0 ? "" : value.slice(separator + 1).trim();
    let address;
    try {
      address = normalizeBatchAddress(input);
      if (/\p{Cc}/u.test(name)) {
        throw new Error("服务器名称不能包含控制字符");
      }
    } catch (error) {
      errors.push({ line, reason: error.message });
      continue;
    }

    const key = address.toLowerCase();
    if (seen.has(key)) {
      duplicateCount++;
      continue;
    }
    seen.add(key);
    servers.push({ line, address, name });
  }

  return { servers: errors.length ? [] : servers, errors, duplicateCount };
}

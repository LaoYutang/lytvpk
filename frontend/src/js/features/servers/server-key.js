// 新导入、尚未从后端读回 ID 的收藏使用已规范化的地址。
export function serverKey(server) {
  return server.id ? "id:" + server.id : "address:" + server.address;
}

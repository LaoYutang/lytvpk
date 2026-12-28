// JS string lengths and the Go request budget both count UTF-16 code units.
const MICROSOFT_TEXT_LIMIT = 800;

// A service-wide refusal applies to the whole queue, not to individual rows.
export function stopsMicrosoftBatch(error) {
  return /(?:^|HTTP\s*|状态码\s*[:：]\s*)(?:401|403|429)\b|已限流|翻译服务已更改|批量翻译仅支持/i.test(
    String(error?.message ?? error),
  );
}

// Each display unit keeps its own promise, including protected-term fallbacks.
// Only the network requests are grouped. No delimiter is sent to the translator.
export function createMicrosoftBatchRequest(single, batch, isCurrent) {
  const requests = new Map();
  const pending = [];
  let running = false;
  let stopped;

  async function drain() {
    while (pending.length) {
      let count = 1;
      let units = pending[0].input.length;
      while (count < pending.length && units + pending[count].input.length <= MICROSOFT_TEXT_LIMIT) {
        units += pending[count++].input.length;
      }
      const group = pending.splice(0, count);
      try {
        if (!isCurrent()) throw new Error("已离开物品详情");
        if (stopped) throw stopped;
        // A single long unit still uses the backend's Unicode-aware splitter.
        const values = group.length === 1
          ? [await single(group[0].input)]
          : await batch(group.map(({ input }) => input));
        if (!Array.isArray(values) || values.length !== group.length) {
          throw new Error("翻译结果数量不匹配");
        }
        group.forEach(({ resolve, reject }, index) => {
          const value = values[index];
          if (typeof value === "string" && value.trim()) resolve(value);
          else reject(new Error("没有返回译文"));
        });
      } catch (error) {
        if (stopsMicrosoftBatch(error)) stopped = error;
        group.forEach(({ reject }) => reject(error));
      }
    }
    running = false;
  }

  return (input) => {
    if (requests.has(input)) return requests.get(input);
    const result = new Promise((resolve, reject) => pending.push({ input, resolve, reject }));
    requests.set(input, result);
    if (!running) {
      running = true;
      queueMicrotask(drain);
    }
    return result;
  };
}

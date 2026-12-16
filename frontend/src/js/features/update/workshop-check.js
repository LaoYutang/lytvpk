import { getWorkshopRoute, isCurrentWorkshopRoute } from "../../core/workshop-connection.js";
import { updatePathKey } from "./mod-updates-state.js";

const interval = 24 * 60 * 60 * 1000;

// A manual invocation returns a result AND emits a completion event. Only
// checks started by toggling the setting need the event as their result.
export function createWorkshopChecks({
  getConfig, saveConfig, directory, check, refresh, showUpdates, notify, showError,
}) {
  let running;
  let generation = 0;
  let startupTimer, dailyTimer;

  function enabled() {
    const config = getConfig();
    return config.workshopMetaEnabled && config.workshopUpdateCheckEnabled;
  }

  async function run({ manual = false, isCurrent = () => true, eventResult } = {}) {
    if (!enabled()) return;
    const route = getWorkshopRoute();
    const root = updatePathKey(directory());
    if (eventResult && eventResult.line !== route.line) return;
    if (running && running.generation === generation && isCurrentWorkshopRoute(running.route)) {
      if (manual) running.manual = isCurrent;
      return running.promise;
    }
    const request = { route, generation, manual: manual ? isCurrent : null };
    running = request;
    const current = () => enabled() && generation === request.generation &&
      root === updatePathKey(directory()) && isCurrentWorkshopRoute(route);
    const retry = () => run({ manual: Boolean(request.manual), isCurrent: request.manual || isCurrent });
    function report(error, summary = "") {
      showError({
        title: "更新检查未完成", error, summary, line: route.line,
        fallback: "未能取得工坊更新检查结果，请重新检查。",
        retryLabel: "重新检查", onRetry: retry,
        retryHint: "可以点击“重新检查”再次检查，或在设置中切换线路后重试。",
      });
    }

    async function execute() {
      try {
        if (!root) {
          if (manual) notify("请先选择 MOD 目录", "info");
          return;
        }
        const result = eventResult || await check(manual);
        if (!current() || (result?.root && updatePathKey(result.root) !== root)) return;
        const failed = result?.failed_count;
        const missing = result?.unavailable_count ?? 0;
        if (![result?.total_updates, failed, missing].every(n => Number.isSafeInteger(n) && n >= 0)) {
          report(result?.first_error);
          return;
        }
        const view = await refresh();
        if (!current() || !view) return;

        const missingText = missing ? `${missing} 个工坊项目云端已失效，可能已被作者删除或设为私人。` : "";
        const summary = [
          view.count ? `发现 ${view.count} 个Mod有更新。` : "",
          missingText,
          failed ? `${failed} 个本地 Mod 未能完成检查。` : "",
        ].join("");
        if (!failed) {
          saveConfig({ ...getConfig(), lastUpdateCheckTime: String(Date.now()) });
        }
        if (request.manual && !request.manual()) return;
        if (request.manual && view.count) {
          showUpdates(failed ? summary + (result.first_error || "") : missingText);
        } else if (failed) {
          report(result.first_error, summary);
        } else if (missing) {
          notify(`检测完成，${summary}`, "info");
        } else if (request.manual) {
          const message = result.eligible_count === 0 ? "当前目录没有可检测的工坊 MOD"
            : view.available.length ? "更新任务已在队列中"
            : view.ignored.length ? `暂无可用更新，已忽略 ${view.ignored.length} 项`
            : "检测完成，暂无可用更新";
          notify(message, "success");
        }
      } catch (error) {
        if (current() && (!request.manual || request.manual())) report(error);
      } finally {
        if (running === request) running = null;
      }
    }
    request.promise = execute();
    return request.promise;
  }

  function schedule(startup = false) {
    generation++;
    clearTimeout(startupTimer);
    clearInterval(dailyTimer);
    if (!enabled()) return;
    const checkIfDue = () => {
      const last = Number(getConfig().lastUpdateCheckTime);
      if (!last || Date.now() - last >= interval) void run();
    };
    if (startup) startupTimer = setTimeout(checkIfDue, 30000);
    dailyTimer = setInterval(checkIfDue, 60 * 60 * 1000);
  }

  return {
    manual: (isCurrent) => run({ manual: true, isCurrent }),
    scheduled: () => run(),
    onComplete: (result, fromSetting) => {
      if (fromSetting && result) return run({ eventResult: result });
    },
    schedule,
    invalidate: () => { generation++; },
  };
}

import { createSettingsDropdown } from "./settings-dropdown.js";
import { DOWNLOAD_LIMITS, getConfig, saveConfig, updateConfigCache } from "../../core/config.js";

let pendingSave = null;

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

export function appendDownloadLimitSettings(layout, { isCurrentRender, showNotification, showError }) {
  const panel = layout.querySelector("#settings-panel-network");
  if (!panel || !isCurrentRender()) return;

  const card = element("div", "setting-card");
  const row = element("div", "setting-row");
  const info = element("div", "setting-row-info");
  const label = element("div", "setting-row-label", "同时下载任务数");
  label.id = "settings-download-limit-label";
  const description = element("div", "setting-row-desc", "超过上限的任务会排队。多个任务会共享带宽，调高并不一定能更快下完，反而可能让每个文件下载得更慢。");
  description.id = "settings-download-limit-description";
  const isCurrent = () => isCurrentRender() && card.isConnected;
  const select = createSettingsDropdown({
    id: "settings-max-concurrent-downloads",
    label, description,
    values: DOWNLOAD_LIMITS,
    format: (value) => `${value} 个`,
    isAvailable: () => isCurrent() && !pendingSave,
    onSelect: changeLimit,
  });
  info.append(label, description);
  row.append(info, select.dropdown);
  card.append(element("div", "setting-card-title", "下载设置"), row);
  panel.append(card);

  function sync() {
    if (!isCurrent()) return;
    select.setValue(getConfig().maxConcurrentDownloads);
    select.setDisabled(Boolean(pendingSave));
  }

  async function persist(next, previous) {
    updateConfigCache({ maxConcurrentDownloads: next });
    try {
      await saveConfig({ maxConcurrentDownloads: next });
    } catch (error) {
      updateConfigCache({ maxConcurrentDownloads: previous });
      if (isCurrent()) showError(`保存同时下载任务数失败，已恢复原设置。\n${error}`);
      return;
    }
    if (isCurrent()) showNotification("同时下载任务数已更新", "success");
  }

  // A visit during an earlier save shares its result, including a rollback.
  sync();
  if (pendingSave) pendingSave.then(sync);
  function changeLimit(value) {
    const previous = getConfig().maxConcurrentDownloads;
    const next = Number(value);
    if (next === previous) return;
    select.setDisabled(true);
    pendingSave = persist(next, previous).finally(() => {
      pendingSave = null;
      sync();
    });
    return pendingSave;
  }
}

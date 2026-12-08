export async function renderDiagnosticsPage({
  GetProblemModScanSession,
  openProblemModScanIntro,
  openModelStatsScanModal,
  showConflictModal,
  openVPKUnpackTool,
  openMDMPReportTool,
  openVPKPackTool,
  openSprayTool,
  openSnapshotTool,
  openSteamPlayerLookup,
  refreshFilesKeepFilter,
} = {}) {
  const container = document.getElementById("diagnostics-page-content");
  if (!container) return;

  let problemScanSession = null;
  try {
    problemScanSession = GetProblemModScanSession
      ? await GetProblemModScanSession()
      : null;
  } catch (error) {
    console.warn("读取问题 Mod 查找状态失败:", error);
  }

  const problemScanActive = Boolean(problemScanSession?.active);

  container.innerHTML = `
    <div class="diagnostics-page-shell toolbox-page-shell">
      <div class="diagnostics-page-header">
        <div>
          <h2>工具箱</h2>
          <p>集中放置 Mod 排查、状态验证和常用维护工具。</p>
        </div>
      </div>

      <section class="toolbox-section">
        <div class="toolbox-section-header">
          <h3>诊断工具</h3>
          <p>用于排查 Mod 问题、冲突和资源状态。</p>
        </div>
        <div class="diagnostics-tool-grid">
          <section class="diagnostics-tool-card">
            <div class="diagnostics-tool-icon">${boltIcon()}</div>
            <div class="diagnostics-tool-main">
              <div class="diagnostics-tool-title-row">
                <h3>问题 Mod 查找</h3>
                <span class="diagnostics-status ${problemScanActive ? "is-active" : ""}">
                  ${problemScanActive ? "查找中" : "待开始"}
                </span>
              </div>
              <p>按二分法保留当前测试半区，逐轮缩小单个问题 Mod 的范围。</p>
              ${
                problemScanActive
                  ? `<div class="diagnostics-inline-status">第 ${problemScanSession.round || 1} 轮，剩余 ${problemScanSession.currentCandidates?.length || 0} 个候选</div>`
                  : ""
              }
            </div>
            <button type="button" class="btn btn-primary diagnostics-tool-action" id="diagnostics-problem-scan-btn">
              ${problemScanActive ? "继续查找" : "打开查找工具"}
            </button>
          </section>

          <section class="diagnostics-tool-card">
            <div class="diagnostics-tool-icon is-warning">${conflictIcon()}</div>
            <div class="diagnostics-tool-main">
              <div class="diagnostics-tool-title-row">
                <h3>Mod 冲突检测</h3>
                <span class="diagnostics-status">可检测</span>
              </div>
              <p>扫描当前 Mod 文件覆盖关系，按严重程度查看可能冲突的文件组。</p>
            </div>
            <button type="button" class="btn btn-primary diagnostics-tool-action" id="diagnostics-conflict-check-btn">
              开始检测
            </button>
          </section>

          <section class="diagnostics-tool-card">
            <div class="diagnostics-tool-icon is-model">${modelIcon()}</div>
            <div class="diagnostics-tool-main">
              <div class="diagnostics-tool-title-row">
                <h3>Mod 模型面数检测</h3>
                <span class="diagnostics-status">可检测</span>
              </div>
              <p>读取启用和创意工坊 Mod 内模型的 LOD0 顶点数与三角形数量，快速定位高面数资源。</p>
            </div>
            <button type="button" class="btn btn-primary diagnostics-tool-action" id="diagnostics-model-stats-btn">
              打开检测工具
            </button>
          </section>
        </div>
      </section>

      <section class="toolbox-section">
        <div class="toolbox-section-header">
          <h3>通用工具</h3>
          <p>用于查询玩家资料、处理单个 VPK 文件和执行常见维护操作。</p>
        </div>
        <div class="diagnostics-tool-grid">
          <section class="diagnostics-tool-card">
            <div class="diagnostics-tool-icon is-general">${unpackIcon()}</div>
            <div class="diagnostics-tool-main">
              <div class="diagnostics-tool-title-row">
                <h3>VPK 解包</h3>
                <span class="diagnostics-status">可使用</span>
              </div>
              <p>选择一个系统中的 VPK 文件，再选择目标位置，按 VPK 内部目录结构解包到同名文件夹。</p>
            </div>
            <button type="button" class="btn btn-primary diagnostics-tool-action" id="toolbox-vpk-unpack-btn">
              选择并解包
            </button>
          </section>

          <section class="diagnostics-tool-card">
            <div class="diagnostics-tool-icon is-general">${packIcon()}</div>
            <div class="diagnostics-tool-main">
              <div class="diagnostics-tool-title-row">
                <h3>VPK 打包</h3>
                <span class="diagnostics-status">可使用</span>
              </div>
              <p>选择一个目录（VPK 根目录，即 materials/scripts 等的父目录），打包为 .vpk 文件，可放入 addons 或自选位置。</p>
            </div>
            <button type="button" class="btn btn-primary diagnostics-tool-action" id="toolbox-vpk-pack-btn">
              选择并打包
            </button>
          </section>
        </div>
      </section>
    </div>
  `;

  appendMDMPReportTool(container, openMDMPReportTool);
  appendSnapshotTool(container, openSnapshotTool, refreshFilesKeepFilter);
  appendSprayTool(container, openSprayTool, refreshFilesKeepFilter);
  prependSteamPlayerTool(container, openSteamPlayerLookup);

  document
    .getElementById("diagnostics-problem-scan-btn")
    ?.addEventListener("click", () => {
      openProblemModScanIntro?.();
    });

  document
    .getElementById("diagnostics-conflict-check-btn")
    ?.addEventListener("click", () => {
      showConflictModal?.();
    });

  document
    .getElementById("diagnostics-model-stats-btn")
    ?.addEventListener("click", () => {
      openModelStatsScanModal?.();
    });

  document
    .getElementById("toolbox-vpk-unpack-btn")
    ?.addEventListener("click", () => {
      openVPKUnpackTool?.();
    });

  document
    .getElementById("toolbox-vpk-pack-btn")
    ?.addEventListener("click", () => {
      openVPKPackTool?.({ refreshFilesKeepFilter });
    });
}

function boltIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M14 2 4 14h7l-1 8 10-12h-7l1-8z"/></svg>`;
}

function conflictIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M10.3 3.6 2.5 18a2 2 0 0 0 1.8 3h15.4a2 2 0 0 0 1.8-3L13.7 3.6a2 2 0 0 0-3.4 0z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>`;
}

function modelIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 4 7.2v9.6L12 21l8-4.2V7.2L12 3Z"/><path d="m4 7.2 8 4.2 8-4.2"/><path d="M12 11.4V21"/><path d="m8.2 5.2 8 4.2"/></svg>`;
}

function unpackIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M21 8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16Z"/><path d="m3.3 7 8.7 5 8.7-5"/><path d="M12 22V12"/></svg>`;
}

function appendMDMPReportTool(container, openMDMPReportTool) {
  const grids = container.querySelectorAll(".diagnostics-tool-grid");
  const diagnosticsGrid = grids[0];
  if (!diagnosticsGrid) return;

  const card = document.createElement("section");
  card.className = "diagnostics-tool-card";

  const icon = document.createElement("div");
  icon.className = "diagnostics-tool-icon is-dump";
  icon.appendChild(createDumpIcon());

  const main = document.createElement("div");
  main.className = "diagnostics-tool-main";
  const row = document.createElement("div");
  row.className = "diagnostics-tool-title-row";
  const title = document.createElement("h3");
  title.textContent = "崩溃转储查看器";
  const status = document.createElement("span");
  status.className = "diagnostics-status";
  status.textContent = "可解析";
  row.append(title, status);
  const desc = document.createElement("p");
  desc.textContent =
    "选择 .mdmp 或 .dmp 文件，查看异常、线程、模块、内存范围和原始 stream 信息。";
  main.append(row, desc);

  const button = document.createElement("button");
  button.type = "button";
  button.className = "btn btn-primary diagnostics-tool-action";
  button.textContent = "选择并查看";
  button.addEventListener("click", () => openMDMPReportTool?.());

  card.append(icon, main, button);
  diagnosticsGrid.appendChild(card);
}

function appendSprayTool(container, openSprayTool, refreshFilesKeepFilter) {
  const grids = container.querySelectorAll(".diagnostics-tool-grid");
  const generalGrid = grids[1];
  if (!generalGrid) return;

  const card = document.createElement("section");
  card.className = "diagnostics-tool-card";

  const icon = document.createElement("div");
  icon.className = "diagnostics-tool-icon is-spray";
  icon.appendChild(createSprayIcon());

  const main = document.createElement("div");
  main.className = "diagnostics-tool-main";
  const row = document.createElement("div");
  row.className = "diagnostics-tool-title-row";
  const title = document.createElement("h3");
  title.textContent = "喷漆制作";
  const status = document.createElement("span");
  status.className = "diagnostics-status";
  status.textContent = "可制作";
  row.append(title, status);
  const desc = document.createElement("p");
  desc.textContent = "导入图片或 GIF，预览并保存 VTF/VMT 喷漆文件。";
  main.append(row, desc);

  const button = document.createElement("button");
  button.type = "button";
  button.className = "btn btn-primary diagnostics-tool-action";
  button.textContent = "打开制作工具";
  button.addEventListener("click", () =>
    openSprayTool?.({ refreshFilesKeepFilter })
  );

  card.append(icon, main, button);
  const secondPosition = generalGrid.children[1] || null;
  generalGrid.insertBefore(card, secondPosition);
}

function appendSnapshotTool(container, openSnapshotTool, refreshFilesKeepFilter) {
  const grids = container.querySelectorAll(".diagnostics-tool-grid");
  const generalGrid = grids[1];
  if (!generalGrid) return;

  const card = document.createElement("section");
  card.className = "diagnostics-tool-card";

  const icon = document.createElement("div");
  icon.className = "diagnostics-tool-icon is-snapshot";
  icon.appendChild(createSnapshotIcon());

  const main = document.createElement("div");
  main.className = "diagnostics-tool-main";
  const row = document.createElement("div");
  row.className = "diagnostics-tool-title-row";
  const title = document.createElement("h3");
  title.textContent = "Mod 快照";
  const status = document.createElement("span");
  status.className = "diagnostics-status";
  status.textContent = "可恢复";
  row.append(title, status);
  const desc = document.createElement("p");
  desc.textContent = "保存当前启用状态或完整备份，恢复前可预览每一项文件变化。";
  main.append(row, desc);

  const button = document.createElement("button");
  button.type = "button";
  button.className = "btn btn-primary diagnostics-tool-action";
  button.textContent = "打开快照工具";
  button.addEventListener("click", () =>
    openSnapshotTool?.({ refreshFilesKeepFilter })
  );

  card.append(icon, main, button);
  generalGrid.prepend(card);
}

function prependSteamPlayerTool(container, openSteamPlayerLookup) {
  const generalGrid = container.querySelectorAll(".diagnostics-tool-grid")[1];
  if (!generalGrid) return;

  const card = document.createElement("section");
  card.className = "diagnostics-tool-card";

  const icon = document.createElement("div");
  icon.className = "diagnostics-tool-icon is-general";
  icon.appendChild(createSteamPlayerIcon());

  const main = document.createElement("div");
  main.className = "diagnostics-tool-main";
  const row = document.createElement("div");
  row.className = "diagnostics-tool-title-row";
  const title = document.createElement("h3");
  title.textContent = "Steam 玩家信息查询";
  row.appendChild(title);
  const description = document.createElement("p");
  description.textContent = "查看公开 Steam 资料和《求生之路 2》统计，并对比多位玩家。";
  main.append(row, description);

  const button = document.createElement("button");
  button.type = "button";
  button.id = "toolbox-steam-player-btn";
  button.className = "btn btn-primary diagnostics-tool-action";
  button.textContent = "打开查询";
  button.addEventListener("click", () => openSteamPlayerLookup?.());

  card.append(icon, main, button);
  generalGrid.prepend(card);
}

function createSteamPlayerIcon() {
  const svgNS = "http://www.w3.org/2000/svg";
  const icon = document.createElementNS(svgNS, "svg");
  icon.classList.add("icon-svg");
  icon.setAttribute("aria-hidden", "true");
  icon.setAttribute("viewBox", "0 0 24 24");
  icon.setAttribute("fill", "none");
  icon.setAttribute("stroke", "currentColor");
  icon.setAttribute("stroke-width", "2");
  icon.setAttribute("stroke-linecap", "round");
  icon.setAttribute("stroke-linejoin", "round");

  const path = document.createElementNS(svgNS, "path");
  path.setAttribute("d", "M8.5 11a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7ZM3 19v-1.5A4.5 4.5 0 0 1 7.5 13H11m8.2 5.2L22 21m-2-5a3.5 3.5 0 1 1-7 0 3.5 3.5 0 0 1 7 0Z");
  icon.appendChild(path);
  return icon;
}

function createDumpIcon() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon-svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2.3");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  [
    [
      "path",
      { d: "M14 2H7a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V7z" },
    ],
    ["path", { d: "M14 2v5h5" }],
    ["path", { d: "M8 13h8" }],
    ["path", { d: "M8 17h5" }],
    ["path", { d: "M9 9h1" }],
  ].forEach(([tag, attrs]) => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.entries(attrs).forEach(([key, value]) =>
      node.setAttribute(key, value)
    );
    svg.appendChild(node);
  });
  return svg;
}

function createSprayIcon() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon-svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2.3");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  [
    ["path", { d: "M7 3h7l3 3v5H7z" }],
    ["path", { d: "M9 11v3" }],
    ["path", { d: "M15 11v3" }],
    ["path", { d: "M8 14h8v7H8z" }],
    ["path", { d: "M10 18h4" }],
  ].forEach(([tag, attrs]) => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.entries(attrs).forEach(([key, value]) =>
      node.setAttribute(key, value)
    );
    svg.appendChild(node);
  });
  return svg;
}

function packIcon() {
  return `<svg class="icon-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2v8"/><path d="m9 7 3 3 3-3"/><path d="M3 14h18"/><path d="M5 14v5a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2v-5"/></svg>`;
}

function createSnapshotIcon() {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon-svg");
  svg.setAttribute("viewBox", "0 0 24 24");
  svg.setAttribute("fill", "none");
  svg.setAttribute("stroke", "currentColor");
  svg.setAttribute("stroke-width", "2.3");
  svg.setAttribute("stroke-linecap", "round");
  svg.setAttribute("stroke-linejoin", "round");
  [
    ["path", { d: "M4 5h16v14H4z" }],
    ["path", { d: "M8 9h8" }],
    ["path", { d: "M8 13h5" }],
    ["path", { d: "M16 17l2-2-2-2" }],
  ].forEach(([tag, attrs]) => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    Object.entries(attrs).forEach(([key, value]) =>
      node.setAttribute(key, value)
    );
    svg.appendChild(node);
  });
  return svg;
}

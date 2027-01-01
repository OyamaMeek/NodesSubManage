const copyStatus = document.querySelector("#copy-status");
const copyTimers = new WeakMap();

const programUpdatePending = document.querySelector("[data-program-update-pending]");
if (programUpdatePending) {
  const deadline = Date.now() + 15 * 60 * 1000;
  const pollProgramUpdate = async () => {
    try {
      const response = await fetch("/settings/update", { signal: AbortSignal.timeout(5000) });
      if (response.status === 401) {
        window.location.replace("/login");
        return;
      }
      if (response.ok && (await response.text()).trim() !== "pending") {
        window.location.reload();
        return;
      }
    } catch {
      // 服务重启期间，轮询请求可能暂时无法连接。
    }
    if (Date.now() >= deadline) {
      programUpdatePending.textContent = "等待更新结果超时，请刷新页面或检查更新服务日志。";
      return;
    }
    window.setTimeout(pollProgramUpdate, 2000);
  };
  window.setTimeout(pollProgramUpdate, 2000);
}

for (const button of document.querySelectorAll("[data-copy]")) {
  const defaultLabel = button.textContent;
  button.addEventListener("click", async () => {
    const input = document.getElementById(button.dataset.copy);
    if (!input) {
      return;
    }
    try {
      await navigator.clipboard.writeText(input.value);
      if (copyStatus) {
        copyStatus.textContent = "订阅链接已复制。";
      }
      button.textContent = "已复制";
      button.dataset.copied = "true";
      const existing = copyTimers.get(button);
      if (existing) {
        window.clearTimeout(existing);
      }
      copyTimers.set(
        button,
        window.setTimeout(() => {
          button.textContent = defaultLabel;
          delete button.dataset.copied;
          copyTimers.delete(button);
        }, 1800),
      );
    } catch {
      input.focus();
      input.select();
      if (copyStatus) {
        copyStatus.textContent = "订阅链接已选中，可以手动复制。";
      }
    }
  });
}

const exportMenu = document.querySelector(".export-menu");
const actionMenus = [...document.querySelectorAll(".node-actions-menu")];

const resetActionMenu = (menu) => {
  const popover = menu.querySelector(".node-actions-popover");
  if (!popover) {
    return;
  }
  popover.classList.remove("is-floating");
  popover.style.left = "";
  popover.style.top = "";
};

const closeActionMenus = (except = null) => {
  for (const menu of actionMenus) {
    if (menu !== except && menu.open) {
      menu.open = false;
      resetActionMenu(menu);
    }
  }
};

const placeActionMenu = (menu) => {
  const summary = menu.querySelector("summary");
  const popover = menu.querySelector(".node-actions-popover");
  if (!summary || !popover) {
    return;
  }
  popover.classList.add("is-floating");
  popover.style.left = "0px";
  popover.style.top = "0px";
  const base = popover.getBoundingClientRect();
  const trigger = summary.getBoundingClientRect();
  const width = popover.offsetWidth;
  const height = popover.offsetHeight;
  const margin = 8;
  let left = trigger.right - width;
  if (left < margin) {
    left = margin;
  }
  if (left + width > window.innerWidth - margin) {
    left = Math.max(margin, window.innerWidth - margin - width);
  }
  let top = trigger.bottom + 6;
  if (top + height > window.innerHeight - margin && trigger.top - 6 - height >= margin) {
    top = trigger.top - 6 - height;
  }
  popover.style.left = `${Math.round(left - base.left)}px`;
  popover.style.top = `${Math.round(top - base.top)}px`;
};

if (exportMenu) {
  const summary = exportMenu.querySelector("summary");
  exportMenu.addEventListener("toggle", () => {
    if (exportMenu.open) {
      closeActionMenus();
    }
  });
  document.addEventListener("click", (event) => {
    if (exportMenu.open && !exportMenu.contains(event.target)) {
      exportMenu.open = false;
    }
  });
  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && exportMenu.open) {
      exportMenu.open = false;
      if (summary) {
        summary.focus();
      }
    }
  });
}

if (actionMenus.length > 0) {
  for (const menu of actionMenus) {
    menu.addEventListener("toggle", () => {
      if (menu.open) {
        closeActionMenus(menu);
        if (exportMenu && exportMenu.open) {
          exportMenu.open = false;
        }
        placeActionMenu(menu);
      } else {
        resetActionMenu(menu);
      }
    });
  }
  document.addEventListener("click", (event) => {
    for (const menu of actionMenus) {
      if (menu.open && !menu.contains(event.target)) {
        menu.open = false;
        resetActionMenu(menu);
      }
    }
  });
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") {
      return;
    }
    const openMenu = actionMenus.find((menu) => menu.open);
    if (!openMenu) {
      return;
    }
    openMenu.open = false;
    resetActionMenu(openMenu);
    const summary = openMenu.querySelector("summary");
    if (summary) {
      summary.focus();
    }
  });
  window.addEventListener("resize", () => closeActionMenus());
  window.addEventListener("scroll", () => closeActionMenus(), { passive: true });
  for (const scroller of document.querySelectorAll(".table-scroll")) {
    scroller.addEventListener("scroll", () => closeActionMenus(), { passive: true });
  }
}

const exportGroups = document.querySelector(".export-groups");
if (exportGroups) {
  const updateDownload = () => {
    const hasSelection = exportGroups.querySelector("input[name=group]:checked") !== null;
    for (const button of exportGroups.querySelectorAll("button[type=submit]")) {
      button.disabled = !hasSelection;
    }
  };
  exportGroups.addEventListener("change", updateDownload);
  updateDownload();
}

for (const button of document.querySelectorAll(".node-folder-trigger")) {
  const members = document.querySelectorAll(`[data-folder-member="${button.dataset.folderId}"]`);
  button.addEventListener("click", () => {
    const expanded = button.getAttribute("aria-expanded") === "false";
    if (!expanded) {
      closeActionMenus();
    }
    button.setAttribute("aria-expanded", String(expanded));
    for (const row of members) {
      row.hidden = !expanded;
    }
  });
}

const detailsDialog = document.querySelector("#node-details-dialog");
if (detailsDialog) {
  const title = detailsDialog.querySelector("#node-details-title");
  const status = detailsDialog.querySelector("#node-details-status");
  const error = detailsDialog.querySelector("#node-details-error");
  const form = detailsDialog.querySelector("form");
  const config = form.elements.config;
  const revision = form.elements.revision;
  const save = form.querySelector("button[type=submit]");
  const close = form.querySelector("[data-details-close]");
  let pending;
  let saving = false;

  for (const trigger of document.querySelectorAll(".node-details-trigger")) {
    trigger.closest("tr").addEventListener("click", async (event) => {
      if (event.target.closest(".node-actions-cell") || event.target.closest(".node-drag-cell")) {
        return;
      }
      pending?.abort();
      const request = new AbortController();
      pending = request;
      title.textContent = trigger.textContent;
      status.textContent = "正在读取节点配置…";
      error.hidden = true;
      config.value = "";
      config.hidden = true;
      save.disabled = true;
      form.action = trigger.dataset.nodeDetailsUrl;
      trigger.focus({ preventScroll: true });
      detailsDialog.showModal();

      try {
        const response = await fetch(form.action, { signal: request.signal });
        if (!response.ok) {
          throw new Error(`HTTP ${response.status}`);
        }
        const details = await response.json();
        if (!request.signal.aborted && detailsDialog.open) {
          status.textContent = `${details.format} 配置`;
          config.value = details.config;
          revision.value = details.revision;
          config.hidden = false;
          config.scrollTop = 0;
          save.disabled = false;
        }
      } catch {
        if (!request.signal.aborted && detailsDialog.open) {
          status.textContent = "无法读取节点配置，请刷新列表后重试。";
        }
      }
    });
  }

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (save.disabled) {
      return;
    }
    saving = true;
    save.disabled = true;
    close.disabled = true;
    config.readOnly = true;
    error.hidden = true;
    try {
      const response = await fetch(form.action, {
        method: "POST",
        body: new URLSearchParams(new FormData(form)),
      });
      if (response.status === 204) {
        const location = new URL(window.location.href);
        for (const notice of ["nodes_saved", "node_deleted", "group_updated", "folder_updated", "test_url_updated"]) {
          location.searchParams.delete(notice);
        }
        location.searchParams.set("node_updated", "1");
        location.hash = "nodes";
        if (location.search === window.location.search) {
          window.location.reload();
        } else {
          window.location.assign(location);
        }
        return;
      }
      error.textContent = [400, 409].includes(response.status)
        ? await response.text()
        : "无法保存节点配置，请重新打开详情后再试。";
    } catch {
      error.textContent = "无法连接服务，请重试。";
    }
    error.hidden = false;
    saving = false;
    save.disabled = false;
    close.disabled = false;
    config.readOnly = false;
  });

  close.addEventListener("click", () => detailsDialog.close());
  detailsDialog.addEventListener("cancel", (event) => {
    if (saving) {
      event.preventDefault();
    }
  });
  detailsDialog.addEventListener("click", (event) => {
    if (event.target === detailsDialog && !saving) {
      detailsDialog.close();
    }
  });

  detailsDialog.addEventListener("close", () => {
    if (!detailsDialog.open) {
      pending?.abort();
      config.value = "";
      revision.value = "";
      config.hidden = true;
    }
  });
}

const folderDialog = document.querySelector("#node-folder-dialog");
if (folderDialog) {
  const nodeLabel = folderDialog.querySelector("#destination-folder-node");
  const folderSelect = folderDialog.querySelector("#destination-folder");
  const autoOption = folderSelect.querySelector("[data-auto-option]");
  const newFolderInput = folderDialog.querySelector("#new-folder-name");
  const nodeToken = folderDialog.querySelector("input[name=node_token]");
  let lastTrigger = null;

  for (const button of document.querySelectorAll("[data-folder-token]")) {
    button.addEventListener("click", () => {
      const menu = button.closest(".node-actions-menu");
      lastTrigger = menu?.querySelector("summary") || button;
      if (menu) {
        menu.open = false;
        resetActionMenu(menu);
      }
      nodeLabel.textContent = button.dataset.nodeName;
      if (autoOption) {
        autoOption.textContent = button.dataset.autoFolder
          ? `自动（${button.dataset.autoFolder}）`
          : "自动（单独显示）";
      }
      const current = button.dataset.currentFolder || "auto";
      folderSelect.value = current;
      if (folderSelect.value !== current) {
        folderSelect.value = "auto";
      }
      newFolderInput.value = "";
      nodeToken.value = button.dataset.folderToken;
      folderDialog.showModal();
    });
  }

  folderDialog.querySelector("[data-folder-cancel]").addEventListener("click", () => folderDialog.close());
  folderDialog.addEventListener("click", (event) => {
    if (event.target === folderDialog) {
      folderDialog.close();
    }
  });
  folderDialog.addEventListener("close", () => {
    if (lastTrigger && lastTrigger.isConnected) {
      lastTrigger.focus();
    }
  });
}

const nodeCopyNotice = document.querySelector("#node-copy-notice");
const nodeLinkDialog = document.querySelector("#node-link-dialog");
let nodeCopyTimer = 0;

const showNodeCopyNotice = (message, isError) => {
  if (!nodeCopyNotice) {
    return;
  }
  nodeCopyNotice.textContent = message;
  nodeCopyNotice.classList.toggle("error", isError);
  nodeCopyNotice.classList.toggle("success", !isError);
  nodeCopyNotice.setAttribute("role", isError ? "alert" : "status");
  nodeCopyNotice.setAttribute("aria-live", isError ? "assertive" : "polite");
  nodeCopyNotice.hidden = false;
  if (nodeCopyTimer) {
    window.clearTimeout(nodeCopyTimer);
  }
  nodeCopyTimer = window.setTimeout(() => {
    nodeCopyNotice.hidden = true;
    nodeCopyTimer = 0;
  }, isError ? 4500 : 3000);
};

const writeClipboardText = async (text) => {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch {
      // 浏览器禁止或非安全上下文时尝试降级复制。
    }
  }
  const helper = document.createElement("textarea");
  helper.value = text;
  helper.readOnly = true;
  helper.className = "clipboard-helper";
  document.body.append(helper);
  helper.focus();
  helper.select();
  let copied = false;
  try {
    copied = document.execCommand("copy");
  } catch {
    copied = false;
  }
  helper.remove();
  return copied;
};

let linkDialogTrigger = null;
if (nodeLinkDialog) {
  const linkTitle = nodeLinkDialog.querySelector("#node-link-title");
  const linkOutput = nodeLinkDialog.querySelector("#node-link-output");
  nodeLinkDialog.querySelector("[data-link-select]").addEventListener("click", () => {
    linkOutput.focus();
    linkOutput.select();
  });
  nodeLinkDialog.querySelector("[data-link-close]").addEventListener("click", () => nodeLinkDialog.close());
  nodeLinkDialog.addEventListener("click", (event) => {
    if (event.target === nodeLinkDialog) {
      nodeLinkDialog.close();
    }
  });
  nodeLinkDialog.addEventListener("close", () => {
    linkOutput.value = "";
    if (linkDialogTrigger && linkDialogTrigger.isConnected) {
      linkDialogTrigger.focus();
    }
    linkDialogTrigger = null;
  });

  for (const button of document.querySelectorAll("[data-copy-node-link]")) {
    button.addEventListener("click", async () => {
      const menu = button.closest(".node-actions-menu");
      const trigger = menu?.querySelector("summary") || button;
      if (menu) {
        menu.open = false;
        resetActionMenu(menu);
      }
      if (nodeCopyNotice) {
        nodeCopyNotice.hidden = true;
      }
      if (nodeCopyTimer) {
        window.clearTimeout(nodeCopyTimer);
        nodeCopyTimer = 0;
      }
      const linkURL = button.dataset.copyNodeLink;
      const nodeName = button.dataset.nodeName || "节点";
      let fetchedLink = "";
      let fetchFailure = "";
      let redirected = false;
      const loadLink = async () => {
        const response = await fetch(linkURL, { cache: "no-store" });
        if (response.status === 401) {
          redirected = true;
          window.location.replace("/login");
          throw new Error("unauthorized");
        }
        if (!response.ok) {
          const message = (await response.text()).trim();
          fetchFailure = message || (response.status === 404 ? "节点已失效，请刷新列表。" : "无法生成节点链接。");
          throw new Error(fetchFailure);
        }
        const data = await response.json();
        if (!data || typeof data.link !== "string" || data.link === "") {
          fetchFailure = "无法生成节点链接。";
          throw new Error(fetchFailure);
        }
        fetchedLink = data.link;
        return fetchedLink;
      };

      let copied = false;
      const linkPromise = loadLink();
      if (navigator.clipboard?.write && typeof ClipboardItem === "function") {
        try {
          await navigator.clipboard.write([
            new ClipboardItem({
              "text/plain": linkPromise.then((text) => new Blob([text], { type: "text/plain" })),
            }),
          ]);
          copied = true;
        } catch {
          // 浏览器不支持异步 ClipboardItem 或剪贴板权限受限时转入下方处理。
        }
      }
      if (!copied) {
        try {
          await linkPromise;
        } catch {
          // 失败信息已在 fetchFailure 或 redirected 中记录。
        }
      }
      if (redirected) {
        return;
      }
      if (fetchFailure) {
        showNodeCopyNotice(fetchFailure, true);
        if (trigger && trigger.isConnected) {
          trigger.focus();
        }
        return;
      }
      if (!fetchedLink) {
        showNodeCopyNotice("无法连接服务，请重试。", true);
        if (trigger && trigger.isConnected) {
          trigger.focus();
        }
        return;
      }
      if (!copied) {
        copied = await writeClipboardText(fetchedLink);
      }
      if (copied) {
        showNodeCopyNotice(`已复制「${nodeName}」的节点链接。`, false);
        if (trigger && trigger.isConnected) {
          trigger.focus();
        }
        return;
      }
      linkDialogTrigger = trigger;
      linkTitle.textContent = `复制节点链接：${nodeName}`;
      linkOutput.value = fetchedLink;
      nodeLinkDialog.showModal();
      linkOutput.focus();
      linkOutput.select();
    });
  }
}

const surgeTestURLDialog = document.querySelector("#node-surge-test-url-dialog");
if (surgeTestURLDialog) {
  const form = surgeTestURLDialog.querySelector("form");
  const nodeLabel = surgeTestURLDialog.querySelector("#surge-test-url-node");
  const urlInput = surgeTestURLDialog.querySelector("#surge-test-url-input");
  const urlHint = surgeTestURLDialog.querySelector("#surge-test-url-hint");
  const nodeToken = surgeTestURLDialog.querySelector("input[name=node_token]");
  const resetButton = surgeTestURLDialog.querySelector("[data-surge-test-url-reset]");
  let lastTrigger = null;

  for (const button of document.querySelectorAll("[data-surge-test-url-token]")) {
    button.addEventListener("click", () => {
      const menu = button.closest(".node-actions-menu");
      lastTrigger = menu?.querySelector("summary") || button;
      if (menu) {
        menu.open = false;
        resetActionMenu(menu);
      }
      const current = button.dataset.currentSurgeTestUrl || "";
      const defaultURL = button.dataset.defaultSurgeTestUrl || "";
      const defaultSource = button.dataset.defaultSurgeTestUrlSource || "";
      nodeLabel.textContent = button.dataset.nodeName;
      nodeToken.value = button.dataset.surgeTestUrlToken;
      urlInput.value = current;
      urlInput.placeholder = defaultURL || "https://www.gstatic.com/generate_204";
      if (defaultSource === "sakura" && defaultURL) {
        urlHint.textContent = `当前默认按 Sakura 规则使用 ${defaultURL}；填写新地址将覆盖，留空并保存即恢复默认。`;
      } else if (defaultSource === "native" && defaultURL) {
        urlHint.textContent = `当前默认使用节点原配置中的 ${defaultURL}；填写新地址将覆盖，留空并保存即恢复默认。`;
      } else {
        urlHint.textContent = "当前默认跟随 Surge 全局 proxy-test-url；支持 HTTP 或 HTTPS 地址，留空并保存即恢复默认。";
      }
      if (resetButton) {
        resetButton.hidden = current === "";
      }
      surgeTestURLDialog.showModal();
    });
  }

  if (resetButton) {
    resetButton.addEventListener("click", () => {
      urlInput.value = "";
      form.requestSubmit();
    });
  }
  surgeTestURLDialog.querySelector("[data-surge-test-url-cancel]").addEventListener("click", () => {
    surgeTestURLDialog.close();
  });
  surgeTestURLDialog.addEventListener("click", (event) => {
    if (event.target === surgeTestURLDialog) {
      surgeTestURLDialog.close();
    }
  });
  surgeTestURLDialog.addEventListener("close", () => {
    if (lastTrigger && lastTrigger.isConnected) {
      lastTrigger.focus();
    }
  });
}

const groupDialog = document.querySelector("#node-group-dialog");
if (groupDialog) {
  const groupLabel = groupDialog.querySelector("#destination-group-label");
  const groupSelect = groupDialog.querySelector("#destination-group");
  const nodeToken = groupDialog.querySelector("input[name=node_token]");
  let lastTrigger = null;

  for (const button of document.querySelectorAll("[data-group-token]")) {
    button.addEventListener("click", () => {
      const menu = button.closest(".node-actions-menu");
      lastTrigger = menu.querySelector("summary");
      menu.open = false;
      resetActionMenu(menu);
      groupLabel.textContent = button.dataset.nodeName;
      groupSelect.value = button.dataset.currentGroup;
      nodeToken.value = button.dataset.groupToken;
      groupDialog.showModal();
    });
  }

  groupDialog.querySelector("[data-group-cancel]").addEventListener("click", () => groupDialog.close());
  groupDialog.addEventListener("click", (event) => {
    if (event.target === groupDialog) {
      groupDialog.close();
    }
  });
  groupDialog.addEventListener("close", () => {
    lastTrigger?.focus();
  });
}

const sortState = document.querySelector("#node-sort-state");
const sortableBody = document.querySelector(".node-table-sortable tbody");
if (sortState && sortableBody) {
  const sortProfile = sortState.dataset.profile || "";
  const sortFilter = sortState.dataset.filter || "";
  let fullOrder = [...sortState.querySelectorAll("[data-full-order-token]")].map((el) => el.dataset.fullOrderToken);
  let saveQueue = Promise.resolve();

  const collectVisibleTokens = () =>
    [...sortableBody.querySelectorAll("[data-sort-token]")].map((el) => el.dataset.sortToken);

  const mergeVisibleIntoFull = (baseOrder, visibleTokens) => {
    const visibleSet = new Set(visibleTokens);
    const merged = [...baseOrder];
    let cursor = 0;
    for (let i = 0; i < merged.length; i++) {
      if (visibleSet.has(merged[i]) && cursor < visibleTokens.length) {
        merged[i] = visibleTokens[cursor++];
      }
    }
    while (cursor < visibleTokens.length) {
      merged.push(visibleTokens[cursor++]);
    }
    return merged;
  };

  const getFolderMembers = (folderId) =>
    [...sortableBody.querySelectorAll(`tr[data-folder-member="${folderId}"]`)];

  const getUnit = (row) => {
    if (row.classList.contains("node-folder-row")) {
      const folderId = row.querySelector("[data-drag-folder]")?.dataset.dragFolder || "";
      return { kind: "top", lead: row, rows: [row, ...getFolderMembers(folderId)], folderId };
    }
    if (row.dataset.folderMember) {
      return { kind: "member", lead: row, rows: [row], folderId: row.dataset.folderMember };
    }
    return { kind: "top", lead: row, rows: [row], folderId: "" };
  };

  const getTopLevelUnits = () => {
    const units = [];
    for (const row of sortableBody.children) {
      if (row.dataset.folderMember) {
        continue;
      }
      units.push(getUnit(row));
    }
    return units;
  };

  const moveRowsBefore = (rows, refNode) => {
    if (rows.length === 0) {
      return;
    }
    if (rows[rows.length - 1].nextElementSibling === refNode) {
      return;
    }
    for (const row of rows) {
      sortableBody.insertBefore(row, refNode);
    }
  };

  const restoreRows = (snapshot) => {
    for (const row of snapshot) {
      sortableBody.append(row);
    }
  };

  const persistCurrentOrder = (previousSnapshot, previousFullOrder, previousVisibleTokens) => {
    const visibleTokens = collectVisibleTokens();
    if (
      visibleTokens.length === previousVisibleTokens.length &&
      visibleTokens.every((token, index) => token === previousVisibleTokens[index])
    ) {
      return;
    }
    const nextFullOrder = mergeVisibleIntoFull(fullOrder, visibleTokens);
    fullOrder = nextFullOrder;
    const params = new URLSearchParams();
    params.set("profile", sortProfile);
    params.set("mode", "custom");
    if (sortFilter) {
      params.set("filter", sortFilter);
    }
    for (const token of nextFullOrder) {
      params.append("order", token);
    }

    saveQueue = saveQueue.then(async () => {
      try {
        const response = await fetch("/nodes/sort", {
          method: "POST",
          body: params,
          headers: {
            "X-Requested-With": "fetch",
            Accept: "application/json",
          },
        });
        if (response.status === 401) {
          window.location.replace("/login");
          return;
        }
        if (!response.ok) {
          throw new Error(`HTTP ${response.status}`);
        }
        showNodeCopyNotice("节点排序已保存。", false);
      } catch {
        fullOrder = previousFullOrder;
        restoreRows(previousSnapshot);
        showNodeCopyNotice("无法保存节点排序，请刷新后重试。", true);
      }
    });
  };

  let activeDrag = null;

  const unitRect = (unit) => {
    const top = unit.lead.getBoundingClientRect().top;
    let bottom = unit.lead.getBoundingClientRect().bottom;
    for (let i = unit.rows.length - 1; i >= 1; i--) {
      if (!unit.rows[i].hidden) {
        bottom = unit.rows[i].getBoundingClientRect().bottom;
        break;
      }
    }
    return { top, bottom };
  };

  const repositionDragged = (clientY) => {
    if (!activeDrag) {
      return;
    }
    const { unit } = activeDrag;
    if (unit.kind === "member") {
      const siblings = getFolderMembers(unit.folderId).filter((row) => row !== unit.lead);
      if (siblings.length === 0) {
        return;
      }
      let targetRef = siblings[siblings.length - 1].nextElementSibling;
      for (const sibling of siblings) {
        const rect = sibling.getBoundingClientRect();
        if (clientY < rect.top + rect.height / 2) {
          targetRef = sibling;
          break;
        }
      }
      if (targetRef === unit.lead) {
        return;
      }
      moveRowsBefore(unit.rows, targetRef);
      return;
    }

    const others = getTopLevelUnits().filter((candidate) => candidate.lead !== unit.lead);
    if (others.length === 0) {
      return;
    }
    let targetRef = null;
    for (const candidate of others) {
      const rect = unitRect(candidate);
      if (clientY < (rect.top + rect.bottom) / 2) {
        targetRef = candidate.lead;
        break;
      }
    }
    moveRowsBefore(unit.rows, targetRef);
  };

  const tickAutoScroll = () => {
    if (!activeDrag) {
      return;
    }
    const edgeZone = 96;
    const y = activeDrag.clientY;
    let delta = 0;
    if (y < edgeZone) {
      const ratio = Math.min(1.5, (edgeZone - y) / edgeZone);
      delta = -Math.round(5 + ratio * 18);
    } else if (y > window.innerHeight - edgeZone) {
      const ratio = Math.min(1.5, (y - (window.innerHeight - edgeZone)) / edgeZone);
      delta = Math.round(5 + ratio * 18);
    }
    if (delta !== 0) {
      const before = window.scrollY;
      window.scrollBy(0, delta);
      if (window.scrollY !== before) {
        repositionDragged(y);
      }
    }
    activeDrag.rafId = window.requestAnimationFrame(tickAutoScroll);
  };

  const endDrag = (cancelled) => {
    if (!activeDrag) {
      return;
    }
    const drag = activeDrag;
    activeDrag = null;
    if (drag.rafId) {
      window.cancelAnimationFrame(drag.rafId);
    }
    if (drag.handle.hasPointerCapture?.(drag.pointerId)) {
      drag.handle.releasePointerCapture(drag.pointerId);
    }
    document.body.classList.remove("is-sorting");
    sortableBody.classList.remove("is-sorting");
    for (const row of drag.unit.rows) {
      row.classList.remove("is-dragging");
    }
    if (drag.wasExpanded) {
      const members = drag.unit.rows.slice(1);
      for (const row of members) {
        row.hidden = false;
      }
    }
    if (cancelled) {
      restoreRows(drag.snapshot);
      return;
    }
    persistCurrentOrder(drag.snapshot, drag.previousFullOrder, drag.previousVisibleTokens);
  };

  sortableBody.addEventListener("pointerdown", (event) => {
    const handle = event.target.closest(".node-drag-handle");
    if (!handle || (event.pointerType === "mouse" && event.button !== 0)) {
      return;
    }
    const row = handle.closest("tr");
    if (!row) {
      return;
    }
    event.preventDefault();
    closeActionMenus();
    if (exportMenu && exportMenu.open) {
      exportMenu.open = false;
    }
    const unit = getUnit(row);
    const snapshot = [...sortableBody.children];
    const previousFullOrder = [...fullOrder];
    const previousVisibleTokens = collectVisibleTokens();
    let wasExpanded = false;
    if (row.classList.contains("node-folder-row")) {
      const trigger = row.querySelector(".node-folder-trigger");
      if (trigger && trigger.getAttribute("aria-expanded") === "true") {
        wasExpanded = true;
        for (const member of unit.rows.slice(1)) {
          member.hidden = true;
        }
      }
    }
    document.body.classList.add("is-sorting");
    sortableBody.classList.add("is-sorting");
    for (const item of unit.rows) {
      item.classList.add("is-dragging");
    }
    handle.setPointerCapture?.(event.pointerId);
    activeDrag = {
      handle,
      pointerId: event.pointerId,
      unit,
      snapshot,
      previousFullOrder,
      previousVisibleTokens,
      wasExpanded,
      clientY: event.clientY,
      rafId: 0,
    };
    activeDrag.rafId = window.requestAnimationFrame(tickAutoScroll);
  });

  sortableBody.addEventListener("pointermove", (event) => {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) {
      return;
    }
    activeDrag.clientY = event.clientY;
    repositionDragged(event.clientY);
  });

  sortableBody.addEventListener("pointerup", (event) => {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) {
      return;
    }
    endDrag(false);
  });

  sortableBody.addEventListener("pointercancel", (event) => {
    if (!activeDrag || event.pointerId !== activeDrag.pointerId) {
      return;
    }
    endDrag(true);
  });

  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape" && activeDrag) {
      event.preventDefault();
      endDrag(true);
    }
  });

  sortableBody.addEventListener("keydown", (event) => {
    if (event.key !== "ArrowUp" && event.key !== "ArrowDown") {
      return;
    }
    const handle = event.target.closest(".node-drag-handle");
    if (!handle) {
      return;
    }
    const row = handle.closest("tr");
    if (!row) {
      return;
    }
    event.preventDefault();
    const unit = getUnit(row);
    const snapshot = [...sortableBody.children];
    const previousFullOrder = [...fullOrder];
    const previousVisibleTokens = collectVisibleTokens();
    if (unit.kind === "member") {
      const siblings = getFolderMembers(unit.folderId);
      const index = siblings.indexOf(unit.lead);
      if (event.key === "ArrowUp" && index > 0) {
        moveRowsBefore(unit.rows, siblings[index - 1]);
      } else if (event.key === "ArrowDown" && index >= 0 && index < siblings.length - 1) {
        moveRowsBefore(unit.rows, siblings[index + 1].nextElementSibling);
      } else {
        return;
      }
    } else {
      const units = getTopLevelUnits();
      const index = units.findIndex((item) => item.lead === unit.lead);
      if (event.key === "ArrowUp" && index > 0) {
        moveRowsBefore(unit.rows, units[index - 1].lead);
      } else if (event.key === "ArrowDown" && index >= 0 && index < units.length - 1) {
        const nextUnit = units[index + 1];
        moveRowsBefore(unit.rows, nextUnit.rows[nextUnit.rows.length - 1].nextElementSibling);
      } else {
        return;
      }
    }
    handle.focus();
    persistCurrentOrder(snapshot, previousFullOrder, previousVisibleTokens);
  });
}

const deleteDialog = document.querySelector("#node-delete-dialog");
if (deleteDialog) {
  const nodeName = deleteDialog.querySelector("#node-delete-name");
  const nodeToken = deleteDialog.querySelector("input[name=node_token]");
  let lastTrigger = null;

  for (const button of document.querySelectorAll("[data-delete-token]")) {
    button.addEventListener("click", () => {
      const menu = button.closest(".node-actions-menu");
      lastTrigger = menu?.querySelector("summary") || button;
      if (menu) {
        menu.open = false;
        resetActionMenu(menu);
      }
      nodeName.textContent = button.dataset.nodeName;
      nodeToken.value = button.dataset.deleteToken;
      deleteDialog.showModal();
    });
  }

  deleteDialog.querySelector("[data-delete-cancel]").addEventListener("click", () => {
    deleteDialog.close();
  });

  deleteDialog.addEventListener("click", (event) => {
    if (event.target === deleteDialog) {
      deleteDialog.close();
    }
  });

  deleteDialog.addEventListener("close", () => {
    if (lastTrigger && lastTrigger.isConnected) {
      lastTrigger.focus();
    }
  });
}

const importProfile = document.querySelector("#node-profile");
if (importProfile) {
  const groupSelect = document.querySelector("#import-group");
  const defaultGroup = groupSelect.options[0];
  const profileGroups = new Map();
  for (const template of document.querySelectorAll("template[data-import-group-profile]")) {
    profileGroups.set(template.dataset.importGroupProfile, template.content);
  }

  importProfile.addEventListener("change", () => {
    groupSelect.replaceChildren(defaultGroup);
    const groups = profileGroups.get(importProfile.value);
    if (groups) {
      groupSelect.append(groups.cloneNode(true));
    }
    groupSelect.value = defaultGroup.value;
  });
}

const linksInput = document.querySelector("#node-links");
const linksCount = document.querySelector("#links-count");
if (linksInput && linksCount) {
  const updateCount = () => {
    const lines = linksInput.value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
    if (lines.length === 0) {
      linksCount.textContent = "";
      return;
    }
    linksCount.textContent = lines.every((line) => /^[a-z][a-z0-9+.-]*:\/\//i.test(line))
      ? `已输入 ${new Set(lines).size} 条链接`
      : `已输入 ${lines.length} 个非空行`;
  };
  linksInput.addEventListener("input", updateCount);
  updateCount();
}

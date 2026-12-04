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
      if (event.target.closest(".node-actions-cell")) {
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
        for (const notice of ["nodes_saved", "node_deleted", "group_updated", "folder_updated"]) {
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
    const unique = new Set();
    for (const line of linksInput.value.split(/\r?\n/)) {
      const trimmed = line.trim();
      if (trimmed !== "") {
        unique.add(trimmed);
      }
    }
    linksCount.textContent = unique.size > 0 ? `已输入 ${unique.size} 条链接` : "";
  };
  linksInput.addEventListener("input", updateCount);
  updateCount();
}

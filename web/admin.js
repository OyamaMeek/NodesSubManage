const copyStatus = document.querySelector("#copy-status");
const copyTimers = new WeakMap();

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
if (exportMenu) {
  const summary = exportMenu.querySelector("summary");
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

const detailsDialog = document.querySelector("#node-details-dialog");
if (detailsDialog) {
  const title = detailsDialog.querySelector("#node-details-title");
  const status = detailsDialog.querySelector("#node-details-status");
  const panel = detailsDialog.querySelector(".node-config");
  const config = panel.querySelector("code");
  let pending;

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
      config.textContent = "";
      panel.hidden = true;
      trigger.focus({ preventScroll: true });
      detailsDialog.showModal();

      try {
        const response = await fetch(trigger.dataset.nodeDetailsUrl, { signal: request.signal });
        if (!response.ok) {
          throw new Error(`HTTP ${response.status}`);
        }
        const details = await response.json();
        if (!request.signal.aborted && detailsDialog.open) {
          status.textContent = `${details.format} 配置`;
          config.textContent = details.config;
          panel.hidden = false;
          panel.scrollTop = 0;
        }
      } catch {
        if (!request.signal.aborted && detailsDialog.open) {
          status.textContent = "无法读取节点配置，请刷新列表后重试。";
        }
      }
    });
  }

  detailsDialog.addEventListener("click", (event) => {
    if (event.target === detailsDialog) {
      detailsDialog.close();
    }
  });

  detailsDialog.addEventListener("close", () => {
    if (!detailsDialog.open) {
      pending?.abort();
      config.textContent = "";
      panel.hidden = true;
    }
  });
}

const groupDialog = document.querySelector("#node-group-dialog");
if (groupDialog) {
  const groupLabel = groupDialog.querySelector("#destination-group-label");
  const groupSelect = groupDialog.querySelector("#destination-group");
  const nodeToken = groupDialog.querySelector("input[name=node_token]");

  for (const button of document.querySelectorAll("[data-group-token]")) {
    button.addEventListener("click", () => {
      groupLabel.textContent = button.dataset.nodeName;
      groupSelect.value = button.dataset.currentGroup;
      nodeToken.value = button.dataset.groupToken;
      button.focus({ preventScroll: true });
      groupDialog.showModal();
    });
  }

  groupDialog.querySelector("[data-group-cancel]").addEventListener("click", () => groupDialog.close());
  groupDialog.addEventListener("click", (event) => {
    if (event.target === groupDialog) {
      groupDialog.close();
    }
  });
}

const deleteDialog = document.querySelector("#node-delete-dialog");
if (deleteDialog) {
  const nodeName = deleteDialog.querySelector("#node-delete-name");
  const nodeToken = deleteDialog.querySelector("input[name=node_token]");
  let lastTrigger = null;

  for (const button of document.querySelectorAll("[data-delete-token]")) {
    button.addEventListener("click", () => {
      lastTrigger = button;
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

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

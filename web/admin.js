const copyStatus = document.querySelector("#copy-status");

for (const button of document.querySelectorAll("[data-copy]")) {
  button.addEventListener("click", async () => {
    const input = document.getElementById(button.dataset.copy);
    try {
      await navigator.clipboard.writeText(input.value);
      copyStatus.textContent = "订阅链接已复制。";
    } catch {
      input.focus();
      input.select();
      copyStatus.textContent = "订阅链接已选中，可以手动复制。";
    }
  });
}

const deleteDialog = document.querySelector("#node-delete-dialog");
if (deleteDialog) {
  const nodeName = deleteDialog.querySelector("#node-delete-name");
  const nodeToken = deleteDialog.querySelector("input[name=node_token]");

  for (const button of document.querySelectorAll("[data-delete-token]")) {
    button.addEventListener("click", () => {
      nodeName.textContent = button.dataset.nodeName;
      nodeToken.value = button.dataset.deleteToken;
      deleteDialog.showModal();
    });
  }

  deleteDialog.querySelector("[data-delete-cancel]").addEventListener("click", () => deleteDialog.close());
}

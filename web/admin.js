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

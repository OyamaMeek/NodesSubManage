const form = document.querySelector(".auth-form");
const usernameInput = document.querySelector("#username");
const passwordInput = document.querySelector("#password");
const toggleButton = document.querySelector("[data-toggle-password]");
const submitButton = document.querySelector("#submit-btn");
const clientError = document.querySelector("#client-error");

if (usernameInput && passwordInput && usernameInput.value.trim() !== "" && document.activeElement === document.body) {
  passwordInput.focus();
}

if (toggleButton && passwordInput) {
  toggleButton.addEventListener("click", () => {
    const showing = passwordInput.type === "text";
    passwordInput.type = showing ? "password" : "text";
    toggleButton.textContent = showing ? "显示" : "隐藏";
    toggleButton.setAttribute("aria-pressed", String(!showing));
    toggleButton.setAttribute("aria-label", showing ? "显示管理员令牌" : "隐藏管理员令牌");
    passwordInput.focus();
  });
}

function setClientError(message) {
  if (!clientError) {
    return;
  }
  clientError.textContent = message;
  clientError.hidden = message === "";
}

if (form && usernameInput && passwordInput && submitButton) {
  const defaultLabel = submitButton.textContent;

  for (const field of [usernameInput, passwordInput]) {
    field.addEventListener("input", () => setClientError(""));
  }

  form.addEventListener("submit", (event) => {
    if (usernameInput.value.trim() === "") {
      event.preventDefault();
      setClientError("请输入用户名。");
      usernameInput.focus();
      return;
    }
    if (passwordInput.value === "") {
      event.preventDefault();
      setClientError("请输入管理员令牌。");
      passwordInput.focus();
      return;
    }
    setClientError("");
    submitButton.disabled = true;
    submitButton.textContent = "正在验证...";
  });

  window.addEventListener("pageshow", () => {
    submitButton.disabled = false;
    submitButton.textContent = defaultLabel;
  });
}

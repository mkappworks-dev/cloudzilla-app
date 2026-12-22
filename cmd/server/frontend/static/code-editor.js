document.addEventListener('DOMContentLoaded', () => {
  if (!window.CzEditor) return;
  document.querySelectorAll('textarea[data-code-editor]').forEach((textarea) => {
    const pathInput = document.getElementById(textarea.dataset.codePathInput || '');
    const mounted = window.CzEditor.mount(textarea, { filename: pathInput ? pathInput.value : '' });
    if (mounted && pathInput) pathInput.addEventListener('input', () => mounted.setFilename(pathInput.value));
  });
});

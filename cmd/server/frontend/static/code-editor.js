// code-editor.js — swaps each textarea[data-code-editor] for the vendored CodeMirror editor.
// data-code-path-input names the path input whose value picks the language and accessible name.
document.addEventListener('DOMContentLoaded', () => {
  if (!window.CzEditor) return;
  document.querySelectorAll('textarea[data-code-editor]').forEach((textarea) => {
    const pathInput = document.getElementById(textarea.dataset.codePathInput || '');
    const mounted = window.CzEditor.mount(textarea, { filename: pathInput ? pathInput.value : '' });
    if (mounted && pathInput) pathInput.addEventListener('input', () => mounted.setFilename(pathInput.value));
  });
});
